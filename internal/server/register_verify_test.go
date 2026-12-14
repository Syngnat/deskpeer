package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/store"
)

func TestRegistrationEmailVerificationFlowLockoutAndCooldown(t *testing.T) {
	env := newTestEnv(t)

	// 1. Without mailer configured, capabilities reports register_email_verification_required=false
	// and direct registration without a code remains supported for self-hosted servers without SMTP.
	st, body := env.request(http.MethodGet, "/api/v1/auth/capabilities", "", nil)
	if st != http.StatusOK {
		t.Fatalf("GET capabilities = %d (%s)", st, body)
	}
	var caps struct {
		PasswordResetEnabled              bool `json:"password_reset_enabled"`
		RegisterEmailVerificationRequired bool `json:"register_email_verification_required"`
		RegistrationOpen                  bool `json:"registration_open"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		t.Fatalf("unmarshal caps: %v", err)
	}
	if caps.PasswordResetEnabled || caps.RegisterEmailVerificationRequired {
		t.Fatalf("expected email verification disabled without mailer, got %+v", caps)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "nomailer@example.com",
	}); st != http.StatusServiceUnavailable {
		t.Fatalf("register/request-code without mailer = %d, want 503", st)
	}
	if st, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "nomailer@example.com",
		Password: "strong-password-1",
	}); st != http.StatusCreated {
		t.Fatalf("register without mailer = %d (%s), want 201", st, body)
	}

	// 2. Wire SMTP mailer: capabilities now requires email verification on registration.
	fm := &fakeResetMailer{}
	env.server.SetMailer(fm)
	st, body = env.request(http.MethodGet, "/api/v1/auth/capabilities", "", nil)
	if st != http.StatusOK {
		t.Fatalf("GET capabilities with mailer = %d", st)
	}
	_ = json.Unmarshal(body, &caps)
	if !caps.PasswordResetEnabled || !caps.RegisterEmailVerificationRequired {
		t.Fatalf("expected email verification enabled with mailer, got %+v", caps)
	}

	// 3. Direct registration without code MUST be rejected.
	if st, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "verify-me@example.com",
		Password: "strong-password-2",
	}); st != http.StatusBadRequest {
		t.Fatalf("register without code when mailer enabled = %d (%s), want 400", st, body)
	}

	// 4. Disposable and already-registered emails rejected before sending mail.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "spam@mailinator.com",
	}); st != http.StatusBadRequest {
		t.Fatalf("disposable email request-code = %d, want 400", st)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "nomailer@example.com",
	}); st != http.StatusConflict {
		t.Fatalf("already-registered email request-code = %d, want 409", st)
	}
	if fm.count() != 0 {
		t.Fatalf("expected 0 emails sent for rejected requests, got %d", fm.count())
	}

	// 5. Failed SMTP send rolls back code record so retry succeeds without 60s cooldown.
	fm.failErr = errors.New("smtp temporary failure")
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "verify-me@example.com",
	}); st != http.StatusBadGateway {
		t.Fatalf("failed smtp request-code = %d, want 502", st)
	}
	fm.failErr = nil

	// 6. Successful request sends 6-digit registration code and activates 60s cooldown.
	st, body = env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email:  "Verify-Me@Example.com",
		Locale: "zh-Hans",
	})
	if st != http.StatusOK {
		t.Fatalf("register/request-code = %d (%s), want 200", st, body)
	}
	firstSent, ok := fm.latest()
	if !ok || firstSent.Kind != "register" || firstSent.To != "verify-me@example.com" || len(firstSent.Code) != 6 {
		t.Fatalf("unexpected sent email: %+v (ok=%v)", firstSent, ok)
	}
	if st, body := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "verify-me@example.com",
	}); st != http.StatusTooManyRequests {
		t.Fatalf("immediate resend during cooldown = %d (%s), want 429", st, body)
	}

	// 7. Five wrong codes lock out the active code permanently.
	wrongCode := "000000"
	if firstSent.Code == wrongCode {
		wrongCode = "999999"
	}
	for i := 0; i < passwordResetMaxAttempts; i++ {
		if st, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
			Email:    "verify-me@example.com",
			Password: "strong-password-2",
			Code:     wrongCode,
		}); st != http.StatusBadRequest {
			t.Fatalf("wrong attempt %d = %d, want 400", i+1, st)
		}
	}
	// Even the original valid code is now rejected because max attempts exhausted.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "verify-me@example.com",
		Password: "strong-password-2",
		Code:     firstSent.Code,
	}); st != http.StatusBadRequest {
		t.Fatalf("exhausted code should fail even with right digits: %d, want 400", st)
	}

	// 8. Issue a fresh code (bypassing 60s cooldown directly via store for test speed) and register.
	freshCode := "519284"
	if _, err := env.store.CreateEmailVerificationCode(context.Background(), store.EmailVerifyPurposeRegister, "verify-me@example.com", 10*time.Minute, 5, func(id string) string {
		return env.server.hashEmailVerificationCode(store.EmailVerifyPurposeRegister, id, freshCode)
	}); err != nil {
		t.Fatalf("CreateEmailVerificationCode: %v", err)
	}
	st, body = env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "verify-me@example.com",
		Password: "strong-password-2",
		Code:     freshCode,
	})
	if st != http.StatusCreated {
		t.Fatalf("verified register = %d (%s), want 201", st, body)
	}
	// Exceeding registerConfirmAcctLimiter (8 attempts / 15m) returns 429; resetting
	// the limiter verifies replaying the same code fails cleanly with 409 Conflict.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "verify-me@example.com",
		Password: "strong-password-2",
		Code:     freshCode,
	}); st != http.StatusTooManyRequests {
		t.Fatalf("9th attempt on same email within window = %d, want 429", st)
	}
	env.server.registerConfirmAcctLimiter = newAttemptLimiter(passwordResetConfirmAcctLimit, passwordResetConfirmWindow)
	env.server.registerLimiter = newAttemptLimiter(registerAttemptLimit, registerAttemptWindow)
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "verify-me@example.com",
		Password: "strong-password-2",
		Code:     freshCode,
	}); st != http.StatusConflict {
		t.Fatalf("replay verified register = %d, want 409", st)
	}
}

func TestSharedOutboundEmailDailyQuotaEnforcedAcrossRegisterAndReset(t *testing.T) {
	env := newTestEnv(t)
	fm := &fakeResetMailer{}
	env.server.SetMailer(fm)

	// Seed emailCodeAcctDailyLimit codes in SQLite over the past 24h for target@example.com.
	for i := 0; i < emailCodeAcctDailyLimit; i++ {
		if _, err := env.store.CreateEmailVerificationCode(context.Background(), store.EmailVerifyPurposeRegister, "quota@example.com", 10*time.Minute, 5, func(id string) string {
			return env.server.hashEmailVerificationCode(store.EmailVerifyPurposeRegister, id, "123456")
		}); err != nil {
			t.Fatalf("seed code %d: %v", i, err)
		}
	}
	// Reset in-memory burst limiters so only the persistent 24h SQLite quota can reject.
	env.server.passwordResetAccountLimiter = newAttemptLimiter(100, time.Minute)
	env.server.passwordResetIPLimiter = newAttemptLimiter(100, time.Minute)
	env.server.emailCodeIPDailyLimiter = newAttemptLimiter(100, time.Hour)
	// Ensure cooldown doesn't trigger before daily quota by testing password-reset/request (different table for cooldown, shared 24h counter!).
	if st, body := env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email: "quota@example.com",
	}); st != http.StatusTooManyRequests {
		t.Fatalf("expected 429 from persistent 24h per-email quota across register+reset, got %d (%s)", st, body)
	}
	if fm.count() != 0 {
		t.Fatalf("expected 0 emails sent once 24h quota reached, got %d", fm.count())
	}
}

func TestGlobalOutboundEmailQuotasAndSingleIPIsolation(t *testing.T) {
	env := newTestEnv(t)
	fm := &fakeResetMailer{}
	env.server.SetMailer(fm)

	// 1. A single abusive IP sending invalid/disposable requests hits per-IP limit (5/15m)
	// WITHOUT consuming the global outbound email quota.
	for i := 0; i < passwordResetIPAttemptLimit; i++ {
		if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
			Email: "spam@mailinator.com",
		}); st != http.StatusBadRequest {
			t.Fatalf("disposable req %d = %d, want 400", i+1, st)
		}
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "blocked-ip@example.com",
	}); st != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on %dth request from same IP, got %d", passwordResetIPAttemptLimit+1, st)
	}
	if fm.count() != 0 {
		t.Fatalf("expected 0 outbound emails during IP flood, got %d", fm.count())
	}

	// 2. A fresh IP (simulated by resetting IP limiter) still succeeds because global quota wasn't burned.
	env.server.passwordResetIPLimiter = newAttemptLimiter(100, time.Minute)
	env.server.emailCodeIPDailyLimiter = newAttemptLimiter(100, time.Hour)
	if st, body := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "legit-user@example.com",
	}); st != http.StatusOK {
		t.Fatalf("legit user from clean IP = %d (%s), want 200", st, body)
	}
	if fm.count() != 1 {
		t.Fatalf("expected 1 email sent to legit user, got %d", fm.count())
	}

	// 3. Persistent 24h global cap blocks further outbound mail once reached.
	for i := 1; i < emailCodeGlobalDailyLimit; i++ {
		if _, err := env.store.CreateEmailVerificationCode(context.Background(), store.EmailVerifyPurposeRegister, "seed@example.com", 10*time.Minute, 5, func(id string) string {
			return env.server.hashEmailVerificationCode(store.EmailVerifyPurposeRegister, id, "123456")
		}); err != nil {
			t.Fatalf("seed global code %d: %v", i, err)
		}
	}
	if st, body := env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email: "over-global-cap@example.com",
	}); st != http.StatusTooManyRequests {
		t.Fatalf("expected 429 once global 24h cap reached, got %d (%s)", st, body)
	}
	if fm.count() != 1 {
		t.Fatalf("expected no additional emails once global 24h cap reached, got %d", fm.count())
	}
}
