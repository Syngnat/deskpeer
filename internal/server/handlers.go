package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"strings"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/auth"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type createDeviceRequest struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	PublicKey string `json:"public_key"`
	Role      string `json:"role"`
}

const (
	maxAuthEmailLength    = 254
	maxAuthPasswordLength = 1024
	maxDeviceNameLength   = 128
	maxDevicePlatformLen  = 64
	maxDevicePublicKeyLen = 4096
	maxDeviceGroupLen     = 64
	maxDeviceTagsLen      = 256
	maxDeviceMACLen       = 32
	maxDeviceMACCands     = 8
	maxDeviceMACEntryLen  = 64
	maxDeviceIPLen        = 64
	maxDevicesPerUser     = 128
)

func (s *Server) acquireArgon(ctx context.Context) bool {
	if s.argonSem == nil {
		return true
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case s.argonSem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	case <-timer.C:
		return false
	}
}

func (s *Server) releaseArgon() {
	if s.argonSem != nil {
		<-s.argonSem
	}
}

func (s *Server) dummyPassword() string {
	s.dummyHashOnce.Do(func() {
		hash, err := auth.HashPassword("deskpeer-dummy-constant-password")
		if err == nil {
			s.dummyPasswordHash = hash
		}
	})
	return s.dummyPasswordHash
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, loginAttemptWindow, "too many sign-in attempts; try again later")
		return
	}
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Password == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "email and password are required")
		return
	}
	email, ok := normalizeAuthEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
		return
	}
	if !s.loginAccountLimiter.Allow(email) {
		writeRateLimited(w, loginAccountAttemptWindow, "too many sign-in attempts for this account; try again later")
		return
	}
	if len(req.Password) > maxAuthPasswordLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "password is too long")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, store.ErrInvalidDeviceName) {
			writeError(w, http.StatusBadRequest, "invalid_request", "device name cannot be empty")
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			if s.acquireArgon(r.Context()) {
				if dummy := s.dummyPassword(); dummy != "" {
					_, _ = auth.VerifyPassword(dummy, req.Password)
				}
				s.releaseArgon()
			}
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "login failed")
		return
	}
	if !s.acquireArgon(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "authentication service is busy; try again")
		return
	}
	valid, err := auth.VerifyPassword(user.PasswordHash, req.Password)
	s.releaseArgon()
	if err != nil || !valid || user.DisabledAt != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}

	body, err := s.tokenResponse(r.Context(), user)
	if err != nil {
		s.log.Error("issue tokens", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not issue tokens")
		return
	}
	s.audit(r, user.ID, "", "auth.login", "{}")
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		writeError(w, http.StatusForbidden, "registration_disabled", "registration is disabled")
		return
	}
	if !s.registerLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, registerAttemptWindow, "too many registration attempts; try again later")
		return
	}
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	email, ok := normalizeAuthEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
		return
	}
	if isDisposableEmail(email) {
		writeError(w, http.StatusBadRequest, "disposable_email", "use a permanent email address instead")
		return
	}
	if len(req.Password) > maxAuthPasswordLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "password is too long")
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}
	requireEmailVerify := s.currentMailer() != nil
	var verifiedCode string
	if requireEmailVerify {
		if !s.registerConfirmAcctLimiter.Allow(email) {
			writeRateLimited(w, passwordResetConfirmWindow, "too many verification attempts for this email; try again later")
			return
		}
		if strings.TrimSpace(req.Code) == "" {
			writeError(w, http.StatusBadRequest, "verification_code_required", "enter the 6-digit verification code sent to your email")
			return
		}
		code, ok := normalizeResetCode(req.Code)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid_verification_code", "enter the 6-digit verification code")
			return
		}
		verifiedCode = code
	}
	if !s.acquireArgon(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "authentication service is busy; try again")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	s.releaseArgon()
	if err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}
	var user store.User
	if requireEmailVerify {
		user, err = s.store.ConsumeRegistrationCodeAndCreateUser(r.Context(), email, hash, "user", func(codeID, storedHash string) bool {
			return s.verifyEmailVerificationCode(store.EmailVerifyPurposeRegister, codeID, storedHash, verifiedCode)
		})
	} else {
		user, err = s.store.CreateUser(r.Context(), email, hash, "user")
	}
	if err != nil {
		if errors.Is(err, store.ErrInvalidVerificationCode) {
			writeError(w, http.StatusBadRequest, "invalid_verification_code", "verification code is invalid or expired")
			return
		}
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, "email_taken", "email is already registered")
			return
		}
		s.log.Error("register user", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create account")
		return
	}
	body, err := s.tokenResponse(r.Context(), user)
	if err != nil {
		s.log.Error("issue tokens after register", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create account")
		return
	}
	s.audit(r, user.ID, "", "auth.register", "{}")
	writeJSON(w, http.StatusCreated, body)
}

func normalizeAuthEmail(raw string) (string, bool) {
	email := strings.TrimSpace(strings.ToLower(raw))
	if email == "" || len(email) > maxAuthEmailLength {
		return "", false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(addr.Address, email) {
		return "", false
	}
	return email, true
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	access, refresh, user, err := s.store.RotateRefreshToken(r.Context(), req.RefreshToken, s.cfg.AccessTTL, s.cfg.RefreshTTL)
	if err != nil {
		if errors.Is(err, store.ErrInvalidDeviceName) {
			writeError(w, http.StatusBadRequest, "invalid_request", "device name cannot be empty")
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "invalid_refresh_token", "refresh token is invalid or expired")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not rotate refresh token")
		return
	}
	s.audit(r, user.ID, "", "auth.refresh", "{}")
	resp := map[string]any{
		"access_token":  access,
		"refresh_token": refresh,
		"token_type":    "Bearer",
		"expires_in":    int64(s.cfg.AccessTTL.Seconds()),
		"user":          publicUser(user),
	}
	if prefs, err := s.store.GetUserPreferences(r.Context(), user.ID); err == nil {
		resp["preferences"] = prefs
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var auditUserID string
	if access := bearerToken(r.Header.Get("Authorization")); access != "" {
		if user, err := s.store.LookupAuthToken(r.Context(), access, store.TokenAccess); err == nil {
			auditUserID = user.ID
		}
		if err := s.store.RevokeAuthToken(r.Context(), access); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "could not revoke access token")
			return
		}
	}
	if err := s.store.RevokeAuthToken(r.Context(), req.RefreshToken); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not revoke refresh token")
		return
	}
	if auditUserID != "" {
		s.audit(r, auditUserID, "", "auth.logout", "{}")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAgentSession(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing user")
		return
	}
	if s.agentSessionLimiter != nil && !s.agentSessionLimiter.Allow(s.rateLimitIP(r)+"|"+user.ID) {
		writeRateLimited(w, agentSessionAttemptWindow, "too many agent session requests; try again later")
		return
	}
	if err := decodeOptionalEmptyJSON(w, r); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	accessExpiresAt := time.Now().UTC().Add(s.cfg.AccessTTL)
	access, _, err := s.store.CreateAuthToken(r.Context(), user.ID, store.TokenAccess, s.cfg.AccessTTL)
	if err != nil {
		s.log.Error("issue agent access token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not issue agent session")
		return
	}
	refresh, _, err := s.store.CreateAuthToken(r.Context(), user.ID, store.TokenRefresh, s.cfg.RefreshTTL)
	if err != nil {
		_ = s.store.RevokeAuthToken(r.Context(), access)
		s.log.Error("issue agent refresh token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not issue agent session")
		return
	}
	s.audit(r, user.ID, "", "auth.agent_session", "{}")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":      access,
		"refresh_token":     refresh,
		"token_type":        "Bearer",
		"expires_in":        int64(s.cfg.AccessTTL.Seconds()),
		"access_expires_at": accessExpiresAt.Format(time.RFC3339),
		"user":              publicUser(user),
	})
}

func decodeOptionalEmptyJSON(w http.ResponseWriter, r *http.Request) error {
	if r.Body == nil {
		return nil
	}
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var empty struct{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(&empty)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing user")
		return
	}
	out := publicUser(user)
	if prefs, err := s.store.GetUserPreferences(r.Context(), user.ID); err == nil {
		out["preferences"] = prefs
	}
	writeJSON(w, http.StatusOK, out)
}

var registeredThemePresets = []map[string]any{
	{
		"id":      "12t",
		"name":    "12T Obsidian Rose-Gold Workbench",
		"layout":  "workbench_12t",
		"default": true,
	},
	{
		"id":      "n4",
		"name":    "N4 Ceramic Neumorphism",
		"layout":  "workbench_n4",
		"default": false,
	},
	{
		"id":      "minimal",
		"name":    "Minimal",
		"layout":  "workbench_minimal",
		"default": false,
	},
}

func isValidThemePreset(id string) bool {
	return id == "12t" || id == "n4" || id == "minimal"
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing user")
		return
	}
	prefs, err := s.store.GetUserPreferences(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load account preferences")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences":       prefs,
		"available_presets": registeredThemePresets,
	})
}

type updatePreferencesRequest struct {
	ThemePreset           *string `json:"theme_preset"`
	ColorMode             *string `json:"color_mode"`
	Language              *string `json:"language"`
	DefaultCodec          *string `json:"default_codec"`
	BitrateCapMbps        *int    `json:"bitrate_cap_mbps"`
	DefaultTurn           *bool   `json:"default_turn"`
	AutoLockOnDisconnect  *bool   `json:"auto_lock_on_disconnect"`
	DefaultAllowClipboard *bool   `json:"default_allow_clipboard"`
	DefaultAllowFiles     *bool   `json:"default_allow_files"`
	UpdatedAt             *string `json:"updated_at"` // accepted & ignored for client compatibility
}

var errInvalidPreferenceField = errors.New("invalid preference value")

func (s *Server) handleUpdatePreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing user")
		return
	}
	var req updatePreferencesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var badCode, badMsg string
	saved, err := s.store.PatchUserPreferences(r.Context(), user.ID, func(current *store.AccountPreferences) error {
		if req.ThemePreset != nil {
			preset := strings.ToLower(strings.TrimSpace(*req.ThemePreset))
			// Retired "classic" preset normalizes cleanly to "12t" for older clients.
			if preset == "" || preset == "classic" {
				preset = "12t"
			}
			if !isValidThemePreset(preset) {
				badCode, badMsg = "invalid_theme_preset", "unsupported theme preset"
				return errInvalidPreferenceField
			}
			current.ThemePreset = preset
		}
		if req.ColorMode != nil {
			cm := strings.ToLower(strings.TrimSpace(*req.ColorMode))
			if cm != "dark" && cm != "light" && cm != "system" {
				badCode, badMsg = "invalid_color_mode", "unsupported color mode"
				return errInvalidPreferenceField
			}
			current.ColorMode = cm
		}
		if req.Language != nil {
			rawLang := strings.ToLower(strings.TrimSpace(*req.Language))
			switch rawLang {
			case "", "system":
				current.Language = "system"
			case "zh-hans", "zh", "zh-cn":
				current.Language = "zh-Hans"
			case "en", "en-us":
				current.Language = "en"
			default:
				badCode, badMsg = "invalid_language", "unsupported language"
				return errInvalidPreferenceField
			}
		}
		if req.DefaultCodec != nil {
			dc, ok := store.NormalizeVideoCodec(*req.DefaultCodec)
			if !ok {
				badCode, badMsg = "invalid_default_codec", "unsupported default video codec"
				return errInvalidPreferenceField
			}
			current.DefaultCodec = dc
		}
		if req.BitrateCapMbps != nil {
			capMbps := *req.BitrateCapMbps
			if capMbps != 0 && (capMbps < store.MinBitrateCapMbps || capMbps > store.MaxBitrateCapMbps) {
				badCode, badMsg = "invalid_bitrate_cap", "bitrate_cap_mbps must be 0 (auto) or between 4 and 10000"
				return errInvalidPreferenceField
			}
			current.BitrateCapMbps = capMbps
		}
		if req.DefaultTurn != nil {
			current.DefaultTurn = *req.DefaultTurn
		}
		if req.AutoLockOnDisconnect != nil {
			current.AutoLockOnDisconnect = *req.AutoLockOnDisconnect
		}
		if req.DefaultAllowClipboard != nil {
			current.DefaultAllowClipboard = *req.DefaultAllowClipboard
		}
		if req.DefaultAllowFiles != nil {
			current.DefaultAllowFiles = *req.DefaultAllowFiles
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errInvalidPreferenceField) {
			writeError(w, http.StatusBadRequest, badCode, badMsg)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not save account preferences")
		return
	}
	s.broadcastPreferences(r.Context(), user.ID, saved)
	s.audit(r, user.ID, "", "account.preferences.update", `{"theme_preset":"`+saved.ThemePreset+`"}`)
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences":       saved,
		"available_presets": registeredThemePresets,
	})
}

type deviceJSON struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Platform       string               `json:"platform"`
	PublicKey      string               `json:"public_key,omitempty"`
	Role           string               `json:"role"`
	DeviceCode     string               `json:"device_code,omitempty"`
	GroupName      string               `json:"group_name,omitempty"`
	Favorite       bool                 `json:"favorite,omitempty"`
	AuthPolicy     string               `json:"auth_policy,omitempty"`
	MACAddress     string               `json:"mac_address,omitempty"`
	MACCandidates  []store.MACCandidate `json:"mac_candidates,omitempty"`
	LastIP         string               `json:"last_ip,omitempty"`
	PreferredCodec      string                              `json:"preferred_codec,omitempty"`
	Tags                string                              `json:"tags,omitempty"`
	AppVersion          string                              `json:"app_version,omitempty"`
	RemoteUpdateCapable bool                                `json:"remote_update_capable,omitempty"`
	UpdateStatus        *protocol.DeviceUpdateStatusPayload `json:"update_status,omitempty"`
	AccessScope         string                              `json:"access_scope,omitempty"`
	GrantMode      string               `json:"grant_mode,omitempty"`
	GrantID        string               `json:"grant_id,omitempty"`
	Online         bool                 `json:"online"`
	CreatedAt      string               `json:"created_at"`
	LastSeenAt     string               `json:"last_seen_at,omitempty"`
}

func toDeviceJSON(device store.Device) deviceJSON {
	out := deviceJSON{
		ID:             device.ID,
		Name:           device.Name,
		Platform:       device.Platform,
		PublicKey:      device.PublicKey,
		Role:           device.Role,
		DeviceCode:     device.DeviceCode,
		GroupName:      device.GroupName,
		Favorite:       device.Favorite,
		AuthPolicy:     device.AuthPolicy,
		MACAddress:     device.MACAddress,
		MACCandidates:  device.MACCandidates,
		LastIP:         device.LastIP,
		PreferredCodec: device.PreferredCodec,
		Tags:           device.Tags,
		AppVersion:     device.AppVersion,
		CreatedAt:      device.CreatedAt.UTC().Format(time.RFC3339),
	}
	if device.LastSeenAt != nil {
		out.LastSeenAt = device.LastSeenAt.UTC().Format(time.RFC3339)
	}
	return out
}

func sanitizeGuestTarget(d store.Device) store.Device {
	d.LastIP = ""
	d.MACAddress = ""
	d.MACCandidates = nil
	d.GroupName = ""
	d.Tags = ""
	d.Favorite = false
	d.DeviceCode = ""
	return d
}

type updateDeviceRequest struct {
	Name           *string               `json:"name"`
	GroupName      *string               `json:"group_name"`
	Favorite       *bool                 `json:"favorite"`
	AuthPolicy     *string               `json:"auth_policy"`
	MACAddress     *string               `json:"mac_address"`
	MACCandidates  *[]store.MACCandidate `json:"mac_candidates"`
	LastIP         *string               `json:"last_ip"`
	PreferredCodec *string               `json:"preferred_codec"`
	Tags           *string               `json:"tags"`
}

func (s *Server) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	var req updateDeviceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Name != nil && len(strings.TrimSpace(*req.Name)) > maxDeviceNameLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "device name exceeds maximum length")
		return
	}
	if req.GroupName != nil && len(strings.TrimSpace(*req.GroupName)) > maxDeviceGroupLen {
		writeError(w, http.StatusBadRequest, "invalid_request", "group_name exceeds maximum length")
		return
	}
	if req.Tags != nil && len(strings.TrimSpace(*req.Tags)) > maxDeviceTagsLen {
		writeError(w, http.StatusBadRequest, "invalid_request", "tags exceed maximum length")
		return
	}
	if req.AuthPolicy != nil {
		if _, ok := store.NormalizeAuthPolicy(*req.AuthPolicy); !ok {
			writeError(w, http.StatusBadRequest, "invalid_request", "auth_policy must be trusted, pin, or attended")
			return
		}
	}
	if req.PreferredCodec != nil {
		if _, ok := store.NormalizeDevicePreferredCodec(*req.PreferredCodec); !ok {
			writeError(w, http.StatusBadRequest, "invalid_request", "preferred_codec must be av1, hevc, h264, vp9, vp8, or auto")
			return
		}
	}
	if req.MACAddress != nil {
		mac := strings.TrimSpace(*req.MACAddress)
		if len(mac) > maxDeviceMACLen {
			writeError(w, http.StatusBadRequest, "invalid_request", "mac_address exceeds maximum length")
			return
		}
		if mac != "" {
			if hw, err := net.ParseMAC(mac); err != nil || len(hw) != 6 {
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid MAC address format")
				return
			}
		}
	}
	var normalizedMACCands *[]store.MACCandidate
	if req.MACCandidates != nil {
		if len(*req.MACCandidates) > maxDeviceMACCands {
			writeError(w, http.StatusBadRequest, "invalid_request", "mac_candidates exceeds maximum count")
			return
		}
		cleaned := make([]store.MACCandidate, 0, len(*req.MACCandidates))
		seen := make(map[string]struct{}, len(*req.MACCandidates))
		for _, cand := range *req.MACCandidates {
			mac := strings.TrimSpace(cand.MAC)
			hw, err := net.ParseMAC(mac)
			if err != nil || len(hw) != 6 {
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid mac_candidates MAC address format")
				return
			}
			norm := strings.ToUpper(hw.String())
			if _, dup := seen[norm]; dup {
				continue
			}
			iface := strings.TrimSpace(cand.Interface)
			if len(iface) > maxDeviceMACEntryLen {
				writeError(w, http.StatusBadRequest, "invalid_request", "mac_candidates interface exceeds maximum length")
				return
			}
			ipStr := strings.TrimSpace(cand.IPv4)
			if len(ipStr) > maxDeviceMACEntryLen {
				writeError(w, http.StatusBadRequest, "invalid_request", "mac_candidates ipv4 exceeds maximum length")
				return
			}
			if ipStr != "" {
				if addr, err := netip.ParseAddr(ipStr); err != nil || !addr.Is4() {
					writeError(w, http.StatusBadRequest, "invalid_request", "invalid mac_candidates ipv4 format")
					return
				}
			}
			seen[norm] = struct{}{}
			cleaned = append(cleaned, store.MACCandidate{
				MAC:       norm,
				Interface: iface,
				IPv4:      ipStr,
				Wired:     cand.Wired,
				Primary:   cand.Primary,
			})
		}
		normalizedMACCands = &cleaned
	}
	if req.LastIP != nil {
		ipStr := strings.TrimSpace(*req.LastIP)
		if len(ipStr) > maxDeviceIPLen {
			writeError(w, http.StatusBadRequest, "invalid_request", "last_ip exceeds maximum length")
			return
		}
		if ipStr != "" {
			if _, err := netip.ParseAddr(ipStr); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid IP address format")
				return
			}
		}
	}
	updated, err := s.store.UpdateDeviceMetadata(r.Context(), user.ID, deviceID, store.DevicePatch{
		Name:           req.Name,
		GroupName:      req.GroupName,
		Favorite:       req.Favorite,
		AuthPolicy:     req.AuthPolicy,
		MACAddress:     req.MACAddress,
		MACCandidates:  normalizedMACCands,
		LastIP:         req.LastIP,
		PreferredCodec: req.PreferredCodec,
		Tags:           req.Tags,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidDeviceName) {
			writeError(w, http.StatusBadRequest, "invalid_request", "device name cannot be empty")
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			if grant, gErr := s.store.UpdateExternalGrantMetadata(r.Context(), user.ID, deviceID, req.Name, req.GroupName, req.Favorite); gErr == nil {
				if target, _, tErr := s.lookupTargetDeviceAny(r.Context(), deviceID); tErr == nil {
					writeJSON(w, http.StatusOK, s.externalDeviceJSON(target, grant))
					return
				}
			}
			writeError(w, http.StatusNotFound, "not_found", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not update device")
		return
	}
	s.audit(r, user.ID, updated.ID, "device.updated", `{"auth_policy":"`+updated.AuthPolicy+`"}`)
	item := toDeviceJSON(updated)
	if _, online := s.hub.get(updated.ID); online {
		item.Online = true
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	devices, err := s.store.ListDevices(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not list devices")
		return
	}
	out := make([]deviceJSON, 0, len(devices))
	for _, device := range devices {
		item := toDeviceJSON(device)
		s.enrichOwnedDeviceRuntime(&item)
		out = append(out, item)
	}
	if grants, gErr := s.store.ListExternalGrantsForController(r.Context(), user.ID); gErr == nil {
		for _, g := range grants {
			target, _, tErr := s.lookupTargetDeviceAny(r.Context(), g.TargetDeviceID)
			if tErr != nil {
				continue
			}
			out = append(out, s.externalDeviceJSON(target, g))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	var req createDeviceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	platform := strings.TrimSpace(req.Platform)
	publicKey := strings.TrimSpace(req.PublicKey)
	if name == "" || platform == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name and platform are required")
		return
	}
	if len(name) > maxDeviceNameLength || len(platform) > maxDevicePlatformLen || len(publicKey) > maxDevicePublicKeyLen {
		writeError(w, http.StatusBadRequest, "invalid_request", "device field exceeds maximum length")
		return
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role != store.DeviceRoleController && role != store.DeviceRoleWoLRelay {
		role = store.DeviceRoleTarget
	}
	if role == store.DeviceRoleController {
		if reused, ok, err := s.store.FindAndRefreshControllerDevice(r.Context(), user.ID, name, platform, publicKey); err == nil && ok {
			s.audit(r, user.ID, reused.ID, "device.reused", "{}")
			writeJSON(w, http.StatusCreated, toDeviceJSON(reused))
			return
		}
	}
	if existing, err := s.store.ListDevices(r.Context(), user.ID); err == nil && len(existing) >= maxDevicesPerUser {
		if role == store.DeviceRoleController {
			evictedID, evictErr := s.store.DeleteOldestControllerDevice(r.Context(), user.ID, func(id string) bool {
				_, online := s.hub.get(id)
				return online
			})
			if evictErr == nil {
				s.audit(r, user.ID, evictedID, "device.evicted", "{}")
			} else {
				writeError(w, http.StatusTooManyRequests, "device_limit_reached", "maximum device limit reached")
				return
			}
		} else {
			writeError(w, http.StatusTooManyRequests, "device_limit_reached", "maximum device limit reached")
			return
		}
	}
	device, err := s.store.CreateDevice(r.Context(), user.ID, name, platform, publicKey, role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create device")
		return
	}
	s.audit(r, user.ID, device.ID, "device.created", "{}")
	writeJSON(w, http.StatusCreated, toDeviceJSON(device))
}

func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	deviceID := r.PathValue("id")
	device, err := s.store.GetDevice(r.Context(), deviceID)
	if err != nil || device.UserID != user.ID {
		if grant, gErr := s.store.GetExternalGrant(r.Context(), user.ID, deviceID); gErr == nil {
			if target, _, tErr := s.lookupTargetDeviceAny(r.Context(), deviceID); tErr == nil {
				writeJSON(w, http.StatusOK, s.externalDeviceJSON(target, grant))
				return
			}
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusInternalServerError, "internal_error", "could not get device")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "device not found")
		return
	}
	item := toDeviceJSON(device)
	s.enrichOwnedDeviceRuntime(&item)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	if err := s.store.DeleteDevice(r.Context(), user.ID, deviceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			if gErr := s.store.DeleteExternalGrantForController(r.Context(), user.ID, deviceID); gErr == nil {
				s.audit(r, user.ID, deviceID, "external_device.removed", "{}")
				writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
				return
			}
			writeError(w, http.StatusNotFound, "not_found", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not delete device")
		return
	}
	if live, online := s.hub.get(deviceID); online {
		live.close(websocket.StatusPolicyViolation, "device removed")
	}
	s.audit(r, user.ID, deviceID, "device.deleted", "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

type iceTURNNode struct {
	Host       string   `json:"host"`
	Label      string   `json:"label,omitempty"`
	URLs       []string `json:"urls"`
	MaxKbps    int      `json:"max_kbps,omitempty"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
	Custom     bool     `json:"custom,omitempty"`
}

type iceResponse struct {
	URLs       []string      `json:"urls"`
	TurnNodes  []iceTURNNode `json:"turn_nodes,omitempty"`
	Username   string        `json:"username"`
	Credential string        `json:"credential"`
	ExpiresAt  int64         `json:"expires_at"`
}

func (s *Server) handleICE(w http.ResponseWriter, r *http.Request) {
	if !s.iceLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, iceAttemptWindow, "too many ICE requests; try again later")
		return
	}
	user, _ := userFromContext(r.Context())
	now := time.Now().UTC()
	writeJSON(w, http.StatusOK, s.buildICEResponseForUser(r.Context(), user.ID, user.ID, s.cfg.TURNTTL, now))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	return nil
}
