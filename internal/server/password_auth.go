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
	passwordResetIPAttemptLimit   = 10
	passwordResetIPWindow         = 15 * time.Minute
	passwordResetAcctLimit        = 5
	passwordResetAcctWindow       = 30 * time.Minute
	passwordResetConfirmIPLimit   = 15
	passwordResetConfirmAcctLimit = 10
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
	writeJSON(w, http.StatusOK, map[string]any{
		"password_reset_enabled": s.currentMailer() != nil,
		"registration_open":      s.cfg.RegistrationOpen,
	})
}

func (s *Server) handlePasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	sender := s.currentMailer()
	if sender == nil {
		writeError(w, http.StatusServiceUnavailable, "email_not_configured", "password reset email is not configured on this server")
		return
	}
	if !s.passwordResetIPLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, passwordResetIPWindow, "too many password reset requests; try again later")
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
	if !s.passwordResetAccountLimiter.Allow(email) {
		writeRateLimited(w, passwordResetAcctWindow, "too many password reset requests for this account; try again later")
		return
	}
	if lastAt, exists, err := s.store.LatestPasswordResetCreatedAt(r.Context(), email); err == nil && exists {
		elapsed := time.Since(lastAt)
		if elapsed < passwordResetCooldown {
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
			return
		}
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
