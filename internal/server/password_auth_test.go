package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

type capturedResetEmail struct {
	Kind   string
	To     string
	Code   string
	Locale string
	TTL    time.Duration
}

type fakeResetMailer struct {
	mu      sync.Mutex
	sent    []capturedResetEmail
	failErr error
}

func (f *fakeResetMailer) SendPasswordResetCode(_ context.Context, toEmail, code, locale string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return f.failErr
	}
	f.sent = append(f.sent, capturedResetEmail{Kind: "reset", To: toEmail, Code: code, Locale: locale, TTL: ttl})
	return nil
}

func (f *fakeResetMailer) SendRegistrationCode(_ context.Context, toEmail, code, locale string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return f.failErr
	}
	f.sent = append(f.sent, capturedResetEmail{Kind: "register", To: toEmail, Code: code, Locale: locale, TTL: ttl})
	return nil
}

func (f *fakeResetMailer) latest() (capturedResetEmail, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		return capturedResetEmail{}, false
	}
	return f.sent[len(f.sent)-1], true
}

func (f *fakeResetMailer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func TestPasswordResetFullFlowCooldownAttemptsAndTokenRevocation(t *testing.T) {
	env := newTestEnv(t)

	// 1. Without SMTP mailer configured, capabilities reports false and request returns 503.
	st, body := env.request(http.MethodGet, "/api/v1/auth/capabilities", "", nil)
	if st != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/capabilities = %d (%s)", st, body)
	}
	var caps struct {
		PasswordResetEnabled bool `json:"password_reset_enabled"`
		RegistrationOpen     bool `json:"registration_open"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		t.Fatalf("unmarshal caps: %v", err)
	}
	if caps.PasswordResetEnabled {
		t.Fatal("expected password_reset_enabled=false when mailer not configured")
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email: "alice@example.com",
	}); st != http.StatusServiceUnavailable {
		t.Fatalf("password-reset/request without mailer = %d, want 503", st)
	}

	// 2. Wire mock mailer; capabilities now reports enabled=true.
	fm := &fakeResetMailer{}
	env.server.SetMailer(fm)
	st, body = env.request(http.MethodGet, "/api/v1/auth/capabilities", "", nil)
	if st != http.StatusOK {
		t.Fatalf("GET capabilities with mailer = %d", st)
	}
	_ = json.Unmarshal(body, &caps)
	if !caps.PasswordResetEnabled {
		t.Fatal("expected password_reset_enabled=true when mailer configured")
	}

	// 3. Anti-enumeration: unknown email returns 200 OK without sending mail.
	st, body = env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email:  "nobody@example.com",
		Locale: "zh-Hans",
	})
	if st != http.StatusOK {
		t.Fatalf("unknown email reset request = %d (%s), want 200", st, body)
	}
	if fm.count() != 0 {
		t.Fatalf("sent %d emails for unknown user, want 0", fm.count())
	}

	// 4. Register user with email verification code and capture pre-reset tokens.
	st, body = env.request(http.MethodPost, "/api/v1/auth/register/request-code", "", registerCodeRequestBody{
		Email:  "reset-user@example.com",
		Locale: "zh-Hans",
	})
	if st != http.StatusOK {
		t.Fatalf("register/request-code = %d (%s)", st, body)
	}
	regSent, ok := fm.latest()
	if !ok || regSent.Kind != "register" || len(regSent.Code) != 6 {
		t.Fatalf("unexpected registration email: %+v (ok=%v)", regSent, ok)
	}
	st, body = env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "reset-user@example.com",
		Password: "old-password-123",
		Code:     regSent.Code,
	})
	if st != http.StatusCreated {
		t.Fatalf("register = %d (%s)", st, body)
	}
	var regResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &regResp); err != nil {
		t.Fatalf("unmarshal register: %v", err)
	}

	// 5. Failed SMTP send cleans up record so user can retry immediately.
	fm.failErr = errors.New("smtp connection refused")
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email: "reset-user@example.com",
	}); st != http.StatusBadGateway {
		t.Fatalf("failed smtp request = %d, want 502", st)
	}
	fm.failErr = nil

	// 6. Successful reset code request sends 6-digit code and enforces 60s cooldown.
	st, body = env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email:  "RESET-USER@example.com",
		Locale: "zh-Hans",
	})
	if st != http.StatusOK {
		t.Fatalf("reset request = %d (%s), want 200", st, body)
	}
	sent, ok := fm.latest()
	if !ok || len(sent.Code) != 6 || sent.To != "reset-user@example.com" || sent.Locale != "zh-Hans" {
		t.Fatalf("unexpected captured reset email: %+v (ok=%v)", sent, ok)
	}
	if st, coolBody := env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email: "reset-user@example.com",
	}); st != http.StatusTooManyRequests {
		t.Fatalf("immediate repeat reset request = %d (%s), want 429 cooldown", st, coolBody)
	} else {
		var coolResp struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			RetryAfterSec int `json:"retry_after_sec"`
		}
		if err := json.Unmarshal(coolBody, &coolResp); err != nil {
			t.Fatalf("unmarshal cooldown error: %v (%s)", err, coolBody)
		}
		if coolResp.Error.Code != "cooldown_active" || coolResp.RetryAfterSec <= 0 {
			t.Fatalf("unexpected cooldown error body: %+v (%s)", coolResp, coolBody)
		}
	}

	// 7. Wrong code fails; valid code succeeds, updates password, and revokes ALL old tokens.
	wrongCode := "000000"
	if sent.Code == wrongCode {
		wrongCode = "999999"
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/confirm", "", passwordResetConfirmBody{
		Email:       "reset-user@example.com",
		Code:        wrongCode,
		NewPassword: "new-password-456",
	}); st != http.StatusBadRequest {
		t.Fatalf("confirm with wrong code = %d, want 400", st)
	}

	st, body = env.request(http.MethodPost, "/api/v1/auth/password-reset/confirm", "", passwordResetConfirmBody{
		Email:       "reset-user@example.com",
		Code:        sent.Code,
		NewPassword: "new-password-456",
	})
	if st != http.StatusOK {
		t.Fatalf("confirm with valid code = %d (%s), want 200", st, body)
	}

	// Replay of the same code must fail.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/confirm", "", passwordResetConfirmBody{
		Email:       "reset-user@example.com",
		Code:        sent.Code,
		NewPassword: "another-password-789",
	}); st != http.StatusBadRequest {
		t.Fatalf("replay reset code = %d, want 400", st)
	}

	// Old access and refresh tokens must be revoked.
	if st, _ := env.request(http.MethodGet, "/api/v1/me", regResp.AccessToken, nil); st != http.StatusUnauthorized {
		t.Fatalf("old access token after password reset = %d, want 401", st)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: regResp.RefreshToken}); st != http.StatusUnauthorized {
		t.Fatalf("old refresh token after password reset = %d, want 401", st)
	}

	// Old password fails login; new password succeeds.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email:    "reset-user@example.com",
		Password: "old-password-123",
	}); st != http.StatusUnauthorized {
		t.Fatalf("login with old password = %d, want 401", st)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email:    "reset-user@example.com",
		Password: "new-password-456",
	}); st != http.StatusOK {
		t.Fatalf("login with new password = %d, want 200", st)
	}
}

func TestPasswordResetLocksCodeAfterFiveFailedAttempts(t *testing.T) {
	env := newTestEnv(t)

	if st, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "lockout@example.com",
		Password: "start-password-1",
	}); st != http.StatusCreated {
		t.Fatalf("register = %d", st)
	}
	fm := &fakeResetMailer{}
	env.server.SetMailer(fm)
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/request", "", passwordResetRequestBody{
		Email: "lockout@example.com",
	}); st != http.StatusOK {
		t.Fatalf("reset request = %d", st)
	}
	sent, ok := fm.latest()
	if !ok {
		t.Fatal("missing reset email")
	}
	wrong := "111111"
	if sent.Code == wrong {
		wrong = "222222"
	}
	for i := 0; i < passwordResetMaxAttempts; i++ {
		if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/confirm", "", passwordResetConfirmBody{
			Email:       "lockout@example.com",
			Code:        wrong,
			NewPassword: "next-password-2",
		}); st != http.StatusBadRequest {
			t.Fatalf("attempt %d = %d, want 400", i+1, st)
		}
	}
	// Even with the real code, 6th attempt must now fail because max_attempts exhausted.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/password-reset/confirm", "", passwordResetConfirmBody{
		Email:       "lockout@example.com",
		Code:        sent.Code,
		NewPassword: "next-password-2",
	}); st != http.StatusBadRequest {
		t.Fatalf("valid code after 5 failed attempts = %d, want 400", st)
	}
}

func TestChangePasswordAuthenticatedFlowAndTokenRotation(t *testing.T) {
	env := newTestEnv(t)

	// Unauthenticated request rejected.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/change-password", "", changePasswordBody{
		CurrentPassword: "abc",
		NewPassword:     "def123",
	}); st != http.StatusUnauthorized {
		t.Fatalf("unauthenticated change-password = %d, want 401", st)
	}

	st, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email:    "changepw@example.com",
		Password: "initial-password-1",
	})
	if st != http.StatusCreated {
		t.Fatalf("register = %d (%s)", st, body)
	}
	var sess1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(body, &sess1)

	// Second session representing another device.
	st, body = env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email:    "changepw@example.com",
		Password: "initial-password-1",
	})
	if st != http.StatusOK {
		t.Fatalf("second login = %d", st)
	}
	var sess2 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(body, &sess2)

	// Wrong current password -> 401.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/change-password", sess1.AccessToken, changePasswordBody{
		CurrentPassword: "wrong-password",
		NewPassword:     "updated-password-2",
	}); st != http.StatusUnauthorized {
		t.Fatalf("wrong current password = %d, want 401", st)
	}

	// Weak password -> 400.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/change-password", sess1.AccessToken, changePasswordBody{
		CurrentPassword: "initial-password-1",
		NewPassword:     "123",
	}); st != http.StatusBadRequest {
		t.Fatalf("weak new password = %d, want 400", st)
	}

	// Same password -> 400.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/change-password", sess1.AccessToken, changePasswordBody{
		CurrentPassword: "initial-password-1",
		NewPassword:     "initial-password-1",
	}); st != http.StatusBadRequest {
		t.Fatalf("same password = %d, want 400", st)
	}

	// Valid change-password succeeds, rotates tokens, and revokes both old sessions.
	st, body = env.request(http.MethodPost, "/api/v1/auth/change-password", sess1.AccessToken, changePasswordBody{
		CurrentPassword: "initial-password-1",
		NewPassword:     "updated-password-2",
	})
	if st != http.StatusOK {
		t.Fatalf("change-password = %d (%s), want 200", st, body)
	}
	var rotated struct {
		OK           bool   `json:"ok"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatalf("unmarshal rotated tokens: %v", err)
	}
	if !rotated.OK || rotated.AccessToken == "" || rotated.RefreshToken == "" {
		t.Fatalf("expected rotated tokens in response, got %+v", rotated)
	}

	// Old tokens from BOTH sessions must now be rejected.
	if st, _ := env.request(http.MethodGet, "/api/v1/me", sess1.AccessToken, nil); st != http.StatusUnauthorized {
		t.Fatalf("old sess1 access token = %d, want 401", st)
	}
	if st, _ := env.request(http.MethodGet, "/api/v1/me", sess2.AccessToken, nil); st != http.StatusUnauthorized {
		t.Fatalf("old sess2 access token = %d, want 401", st)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: sess2.RefreshToken}); st != http.StatusUnauthorized {
		t.Fatalf("old sess2 refresh token = %d, want 401", st)
	}

	// New rotated token works immediately.
	if st, _ := env.request(http.MethodGet, "/api/v1/me", rotated.AccessToken, nil); st != http.StatusOK {
		t.Fatalf("rotated access token /me = %d, want 200", st)
	}

	// Login with new password works; old password fails.
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email:    "changepw@example.com",
		Password: "initial-password-1",
	}); st != http.StatusUnauthorized {
		t.Fatalf("login with old password = %d, want 401", st)
	}
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email:    "changepw@example.com",
		Password: "updated-password-2",
	}); st != http.StatusOK {
		t.Fatalf("login with new password = %d, want 200", st)
	}
}
