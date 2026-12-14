package main

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/config"
	"syngnat.top/deskpeer/internal/server"
	"syngnat.top/deskpeer/internal/store"
)

type desktopMockMailer struct {
	mu   sync.Mutex
	code string
	to   string
}

func (m *desktopMockMailer) SendPasswordResetCode(_ context.Context, toEmail, code, _ string, _ time.Duration) error {
	m.mu.Lock()
	m.to = toEmail
	m.code = code
	m.mu.Unlock()
	return nil
}

func (m *desktopMockMailer) last() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.to, m.code
}

func TestDesktopPasswordResetAndChangePasswordIntegration(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.Config{
		Dev:              true,
		TURNSecret:       "test-turn-secret",
		TURNURLs:         []string{"turn:127.0.0.1:3478?transport=udp"},
		AccessTTL:        15 * time.Minute,
		RefreshTTL:       24 * time.Hour,
		EnrollmentTTL:    10 * time.Minute,
		TURNTTL:          time.Hour,
		RegistrationOpen: true,
	}
	srv := server.New(cfg, st, nil)
	t.Cleanup(srv.Close)
	mm := &desktopMockMailer{}
	srv.SetMailer(mm)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	c := client.New(ts.URL)
	user, err := c.Register(context.Background(), "desktop-pw@example.com", "init-pass-1")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 1. Logged-in ChangePassword rotates tokens on client and updates password.
	oldAccess, oldRefresh := c.Tokens()
	if _, err := c.ChangePassword(context.Background(), "init-pass-1", "changed-pass-2"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	newAccess, newRefresh := c.Tokens()
	if newAccess == "" || newRefresh == "" || newAccess == oldAccess || newRefresh == oldRefresh {
		t.Fatalf("expected rotated tokens after ChangePassword")
	}
	if _, err := c.Me(context.Background()); err != nil {
		t.Fatalf("Me with rotated access token failed: %v", err)
	}

	// 2. Forgot password via email verification code resets password and revokes previous session.
	res, err := c.RequestPasswordReset(context.Background(), user.Email, "zh-Hans")
	if err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	if !res.OK || res.CooldownSec <= 0 {
		t.Fatalf("unexpected reset request response: %+v", res)
	}
	to, code := mm.last()
	if to != user.Email || len(code) != 6 {
		t.Fatalf("captured email=(%q,%q), want (%q, 6-digit)", to, code, user.Email)
	}
	if err := c.ConfirmPasswordReset(context.Background(), user.Email, code, "final-reset-pass-3"); err != nil {
		t.Fatalf("ConfirmPasswordReset: %v", err)
	}
	if _, err := c.Me(context.Background()); err == nil {
		t.Fatal("expected previous access token to be revoked after password reset")
	}
	if _, err := c.Login(context.Background(), user.Email, "final-reset-pass-3"); err != nil {
		t.Fatalf("Login with reset password failed: %v", err)
	}
}
