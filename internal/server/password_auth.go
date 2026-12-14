package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/auth"
	"syngnat.top/deskpeer/internal/mailer"
	"syngnat.top/deskpeer/internal/store"
)

const (
	passwordResetCodeTTL          = 10 * time.Minute
	passwordResetCooldown         = 60 * time.Second
	passwordResetMaxAttempts      = 5
	passwordResetIPAttemptLimit   = 5
	passwordResetIPWindow         = 15 * time.Minute
	passwordResetAcctLimit        = 3
	passwordResetAcctWindow       = 30 * time.Minute
	emailCodeAcctDailyLimit       = 5
	emailCodeIPDailyLimit         = 12
	emailCodeDailyWindow          = 24 * time.Hour
	emailCodeGlobalHourlyLimit    = 30
	emailCodeGlobalHourlyWindow   = time.Hour
	emailCodeGlobalDailyLimit     = 120
	passwordResetConfirmIPLimit   = 10
	passwordResetConfirmAcctLimit = 8
	passwordResetConfirmWindow    = 15 * time.Minute
	changePasswordAttemptLimit    = 10
	changePasswordAttemptWindow   = 15 * time.Minute
)

type passwordResetRequestBody struct {
	Email  string `json:"email"`
	Locale string `json:"locale,omitempty"`
}

type passwordResetConfirmBody struct {
	Email       string `json:"email"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

type changePasswordBody struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// SetMailer overrides the server's outbound email sender (primarily for tests).
func (s *Server) SetMailer(sender mailer.Sender) {
	s.mailerMu.Lock()
	s.mailer = sender
	s.mailerMu.Unlock()
}

func (s *Server) currentMailer() mailer.Sender {
	s.mailerMu.RLock()
	m := s.mailer
	s.mailerMu.RUnlock()
	return m
}

func generateNumericResetCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func normalizeResetCode(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 6 {
		return "", false
	}
	for i := 0; i < 6; i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return "", false
		}
	}
	return trimmed, true
}

func (s *Server) hashPasswordResetCode(codeID, code string) string {
	mac := hmac.New(sha256.New, []byte("deskpeer:password-reset:v1:"+s.cfg.EffectiveDataKey()))
	_, _ = mac.Write([]byte(codeID))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyPasswordResetCode(codeID, storedHash, candidateCode string) bool {
	expected := s.hashPasswordResetCode(codeID, candidateCode)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(storedHash)) == 1
}

func (s *Server) handleAuthCapabilities(w http.ResponseWriter, _ *http.Request) {
	mailEnabled := s.currentMailer() != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"password_reset_enabled":               mailEnabled,
		"register_email_verification_required": mailEnabled,
		"registration_open":                    s.cfg.RegistrationOpen,
	})
}

func (s *Server) allowOutboundEmailIP(w http.ResponseWriter, r *http.Request) bool {
	ip := s.rateLimitIP(r)
	if !s.passwordResetIPLimiter.Allow(ip) {
		writeRateLimited(w, passwordResetIPWindow, "too many verification email requests; try again later")
		return false
	}
	if !s.emailCodeIPDailyLimiter.Allow(ip) {
		writeRateLimited(w, time.Hour, "daily verification email limit reached for this network; try again later")
		return false
	}
	return true
}

// allowOutboundEmailGlobal enforces server-wide hourly and persistent 24-hour
// outbound SMTP caps immediately before issuing an actual email, so rejected or
// single-IP abusive traffic cannot exhaust the global quota for legitimate users.
func (s *Server) allowOutboundEmailGlobal(w http.ResponseWriter, r *http.Request) bool {
	if count, err := s.store.CountRecentOutboundCodesGlobal(r.Context(), time.Now().UTC().Add(-emailCodeDailyWindow)); err == nil && count >= emailCodeGlobalDailyLimit {
		writeRateLimited(w, time.Hour, "verification email service daily limit reached; try again later")
		return false
	}
	if !s.emailCodeGlobalHourlyLimiter.Allow("global") {
		writeRateLimited(w, 10*time.Minute, "verification email service is busy; try again shortly")
		return false
	}
	return true
}

func (s *Server) writeEmailCooldownIfActive(w http.ResponseWriter, lastAt time.Time, exists bool) bool {
	if !exists {
		return false
	}
	elapsed := time.Since(lastAt)
	if elapsed >= passwordResetCooldown {
		return false
	}
	retryAfter := int((passwordResetCooldown - elapsed + time.Second - 1) / time.Second)
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error": map[string]any{
			"code":    "cooldown_active",
			"message": fmt.Sprintf("please wait %d seconds before requesting another verification code", retryAfter),
		},
		"retry_after_sec": retryAfter,
	})
	return true
}

func (s *Server) allowOutboundEmailForRecipient(w http.ResponseWriter, r *http.Request, email string) bool {
	if !s.passwordResetAccountLimiter.Allow(email) {
		writeRateLimited(w, passwordResetAcctWindow, "too many verification email requests for this email; try again later")
		return false
	}
	if count, err := s.store.CountRecentOutboundCodesForEmail(r.Context(), email, time.Now().UTC().Add(-emailCodeDailyWindow)); err == nil && count >= emailCodeAcctDailyLimit {
		writeRateLimited(w, time.Hour, "daily verification email limit reached for this email; try again later")
		return false
	}
	return true
}

func (s *Server) handlePasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	sender := s.currentMailer()
	if sender == nil {
		writeError(w, http.StatusServiceUnavailable, "email_not_configured", "password reset email is not configured on this server")
		return
	}
	if !s.allowOutboundEmailIP(w, r) {
		return
	}
	var req passwordResetRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	email, ok := normalizeAuthEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
		return
	}
	if lastAt, exists, err := s.store.LatestPasswordResetCreatedAt(r.Context(), email); err == nil {
		if s.writeEmailCooldownIfActive(w, lastAt, exists) {
			return
		}
	}
	if !s.allowOutboundEmailForRecipient(w, r, email) {
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			// Anti-enumeration: return identical success shape when email does not exist.
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":             true,
				"cooldown_sec":   int(passwordResetCooldown / time.Second),
				"expires_in_sec": int(passwordResetCodeTTL / time.Second),
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "could not process password reset request")
		return
	}
	if user.DisabledAt != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"cooldown_sec":   int(passwordResetCooldown / time.Second),
			"expires_in_sec": int(passwordResetCodeTTL / time.Second),
		})
		return
	}
	if !s.allowOutboundEmailGlobal(w, r) {
		return
	}

	code, err := generateNumericResetCode()
	if err != nil {
		s.log.Error("generate password reset code", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not generate verification code")
		return
	}
	codeID, err := s.store.CreatePasswordResetCode(r.Context(), user.ID, user.Email, passwordResetCodeTTL, passwordResetMaxAttempts, func(id string) string {
		return s.hashPasswordResetCode(id, code)
	})
	if err != nil {
		s.log.Error("store password reset code", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not store verification code")
		return
	}
	locale := strings.TrimSpace(req.Locale)
	if locale == "" {
		locale = r.Header.Get("Accept-Language")
	}
	if err := sender.SendPasswordResetCode(r.Context(), user.Email, code, locale, passwordResetCodeTTL); err != nil {
		_ = s.store.DeletePasswordResetCode(r.Context(), codeID)
		s.log.Error("send password reset email", "err", err)
		writeError(w, http.StatusBadGateway, "email_send_failed", "failed to send verification email; try again later")
		return
	}

	s.audit(r, user.ID, "", "auth.password_reset_request", "{}")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"cooldown_sec":   int(passwordResetCooldown / time.Second),
		"expires_in_sec": int(passwordResetCodeTTL / time.Second),
	})
}

func (s *Server) handlePasswordResetConfirm(w http.ResponseWriter, r *http.Request) {
	if !s.passwordResetConfirmIPLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, passwordResetConfirmWindow, "too many password reset attempts; try again later")
		return
	}
	var req passwordResetConfirmBody
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	email, ok := normalizeAuthEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
		return
	}
	if !s.passwordResetConfirmAcctLimiter.Allow(email) {
		writeRateLimited(w, passwordResetConfirmWindow, "too many password reset attempts for this account; try again later")
		return
	}
	code, ok := normalizeResetCode(req.Code)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_reset_code", "enter the 6-digit verification code")
		return
	}
	if len(req.NewPassword) > maxAuthPasswordLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "password is too long")
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}
	if !s.acquireArgon(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "authentication service is busy; try again")
		return
	}
	newHash, err := auth.HashPassword(req.NewPassword)
	s.releaseArgon()
	if err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}

	user, err := s.store.ConsumePasswordResetCodeAndSetPassword(r.Context(), email, newHash, func(codeID, storedHash string) bool {
		return s.verifyPasswordResetCode(codeID, storedHash, code)
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidResetCode) {
			writeError(w, http.StatusBadRequest, "invalid_reset_code", "verification code is invalid or expired")
			return
		}
		s.log.Error("confirm password reset", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not reset password")
		return
	}
	s.audit(r, user.ID, "", "auth.password_reset_confirm", "{}")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing user")
		return
	}
	if !s.changePasswordLimiter.Allow(s.rateLimitIP(r) + "|" + user.ID) {
		writeRateLimited(w, changePasswordAttemptWindow, "too many password change attempts; try again later")
		return
	}
	var req changePasswordBody
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.CurrentPassword == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "current password is required")
		return
	}
	if len(req.CurrentPassword) > maxAuthPasswordLength || len(req.NewPassword) > maxAuthPasswordLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "password is too long")
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}
	if req.CurrentPassword == req.NewPassword {
		writeError(w, http.StatusBadRequest, "same_password", "new password must be different from current password")
		return
	}
	if !s.acquireArgon(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "authentication service is busy; try again")
		return
	}
	valid, err := auth.VerifyPassword(user.PasswordHash, req.CurrentPassword)
	s.releaseArgon()
	if err != nil || !valid {
		writeError(w, http.StatusUnauthorized, "invalid_current_password", "current password is incorrect")
		return
	}
	if !s.acquireArgon(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "authentication service is busy; try again")
		return
	}
	newHash, err := auth.HashPassword(req.NewPassword)
	s.releaseArgon()
	if err != nil {
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}

	access, refresh, updatedUser, err := s.store.UpdateUserPasswordAndRotateTokens(r.Context(), user.ID, newHash, s.cfg.AccessTTL, s.cfg.RefreshTTL)
	if err != nil {
		s.log.Error("change password rotate tokens", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not update password")
		return
	}
	s.audit(r, user.ID, "", "auth.change_password", "{}")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"access_token":  access,
		"refresh_token": refresh,
		"token_type":    "Bearer",
		"expires_in":    int64(s.cfg.AccessTTL.Seconds()),
		"user":          publicUser(updatedUser),
	})
}
