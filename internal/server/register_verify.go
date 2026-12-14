package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/store"
)

type registerCodeRequestBody struct {
	Email  string `json:"email"`
	Locale string `json:"locale,omitempty"`
}

func (s *Server) hashEmailVerificationCode(purpose, codeID, code string) string {
	mac := hmac.New(sha256.New, []byte("deskpeer:email-verify:v1:"+s.cfg.EffectiveDataKey()))
	_, _ = mac.Write([]byte(purpose))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(codeID))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyEmailVerificationCode(purpose, codeID, storedHash, candidateCode string) bool {
	expected := s.hashEmailVerificationCode(purpose, codeID, candidateCode)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(storedHash)) == 1
}

func (s *Server) handleRegisterRequestCode(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		writeError(w, http.StatusForbidden, "registration_disabled", "registration is disabled")
		return
	}
	sender := s.currentMailer()
	if sender == nil {
		writeError(w, http.StatusServiceUnavailable, "email_not_configured", "registration verification email is not configured on this server")
		return
	}
	if !s.allowOutboundEmailIP(w, r) {
		return
	}
	var req registerCodeRequestBody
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
	if _, err := s.store.GetUserByEmail(r.Context(), email); err == nil {
		writeError(w, http.StatusConflict, "email_taken", "email is already registered")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "internal_error", "could not process registration verification request")
		return
	}
	if lastAt, exists, err := s.store.LatestEmailVerificationCreatedAt(r.Context(), store.EmailVerifyPurposeRegister, email); err == nil {
		if s.writeEmailCooldownIfActive(w, lastAt, exists) {
			return
		}
	}
	if !s.allowOutboundEmailForRecipient(w, r, email) {
		return
	}
	if !s.allowOutboundEmailGlobal(w, r) {
		return
	}

	code, err := generateNumericResetCode()
	if err != nil {
		s.log.Error("generate registration verification code", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not generate verification code")
		return
	}
	codeID, err := s.store.CreateEmailVerificationCode(r.Context(), store.EmailVerifyPurposeRegister, email, passwordResetCodeTTL, passwordResetMaxAttempts, func(id string) string {
		return s.hashEmailVerificationCode(store.EmailVerifyPurposeRegister, id, code)
	})
	if err != nil {
		s.log.Error("store registration verification code", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not store verification code")
		return
	}
	locale := strings.TrimSpace(req.Locale)
	if locale == "" {
		locale = r.Header.Get("Accept-Language")
	}
	if err := sender.SendRegistrationCode(r.Context(), email, code, locale, passwordResetCodeTTL); err != nil {
		_ = s.store.DeleteEmailVerificationCode(r.Context(), codeID)
		s.log.Error("send registration verification email", "err", err)
		writeError(w, http.StatusBadGateway, "email_send_failed", "failed to send verification email; try again later")
		return
	}

	s.audit(r, "", "", "auth.register_code_request", "{}")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"cooldown_sec":   int(passwordResetCooldown / time.Second),
		"expires_in_sec": int(passwordResetCodeTTL / time.Second),
	})
}
