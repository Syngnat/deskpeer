package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/winlock"
)

type mockAuthServer struct {
	srv                  *httptest.Server
	mu                   sync.Mutex
	nextSeq              int
	agentSessionDisabled atomic.Bool
	agentSessionCalls    atomic.Int32
	refreshCalls         atomic.Int32
	revokedTokens        []string
	activeRefresh        map[string]bool
	activeAccess         map[string]bool
}

func newMockAuthServer(t *testing.T) *mockAuthServer {
	t.Helper()
	m := &mockAuthServer{
		activeRefresh: make(map[string]bool),
		activeAccess:  make(map[string]bool),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/me", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		m.mu.Lock()
		ok := m.activeAccess[tok]
		m.mu.Unlock()
		if !ok {
			http.Error(w, `{"error":"invalid token"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":    "u-1",
			"email": "owner@example.com",
		})
	})
	mux.HandleFunc("/api/v1/auth/agent-session", func(w http.ResponseWriter, r *http.Request) {
		m.agentSessionCalls.Add(1)
		if m.agentSessionDisabled.Load() {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		m.mu.Lock()
		defer m.mu.Unlock()
		if !m.activeAccess[tok] {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		m.nextSeq++
		at := fmt.Sprintf("svc-at-%d", m.nextSeq)
		rt := fmt.Sprintf("svc-rt-%d", m.nextSeq)
		m.activeAccess[at] = true
		m.activeRefresh[rt] = true
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  at,
			"refresh_token": rt,
			"expires_in":    900,
			"user":          map[string]any{"id": "u-1", "email": "owner@example.com"},
		})
	})
	mux.HandleFunc("/api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		m.refreshCalls.Add(1)
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if !m.activeRefresh[req.RefreshToken] {
			http.Error(w, `{"error":"refresh invalid"}`, http.StatusUnauthorized)
			return
		}
		// Single-use refresh token rotation.
		delete(m.activeRefresh, req.RefreshToken)
		m.nextSeq++
		at := fmt.Sprintf("rot-at-%d", m.nextSeq)
		rt := fmt.Sprintf("rot-rt-%d", m.nextSeq)
		m.activeAccess[at] = true
		m.activeRefresh[rt] = true
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  at,
			"refresh_token": rt,
			"expires_in":    900,
			"user":          map[string]any{"id": "u-1", "email": "owner@example.com"},
		})
	})
	mux.HandleFunc("/api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		if req.RefreshToken != "" {
			delete(m.activeRefresh, req.RefreshToken)
			m.revokedTokens = append(m.revokedTokens, req.RefreshToken)
		}
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockAuthServer) seedPair(at, rt string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activeAccess[at] = true
	m.activeRefresh[rt] = true
}

func (m *mockAuthServer) isRefreshValid(rt string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeRefresh[rt]
}

func (m *mockAuthServer) revokedSet() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]bool, len(m.revokedTokens))
	for _, tok := range m.revokedTokens {
		out[tok] = true
	}
	return out
}

func installWinServiceSyncTestHooks(t *testing.T, dir string) (string, string) {
	t.Helper()
	t.Setenv("DESKPEER_SESSION_PATH", filepath.Join(dir, "session.json"))
	svcPath := filepath.Join(dir, "service-session.json")
	statusPath := filepath.Join(dir, "service-auth-status.json")
	prevSvcPath := serviceSessionPathFn
	prevStatusPath := serviceAuthStatusPathFn
	prevSave := saveServiceSessionFn
	prevProc := isWindowsServiceProcessRunningFn
	serviceSessionPathFn = func() string { return svcPath }
	serviceAuthStatusPathFn = func() string { return statusPath }
	saveServiceSessionFn = func(path string, sess sessionstore.Session) error {
		return sessionstore.SaveSession(path, sess)
	}
	isWindowsServiceProcessRunningFn = func(_ *app) bool { return true }
	t.Cleanup(func() {
		serviceSessionPathFn = prevSvcPath
		serviceAuthStatusPathFn = prevStatusPath
		saveServiceSessionFn = prevSave
		isWindowsServiceProcessRunningFn = prevProc
	})
	return svcPath, statusPath
}

func TestEnsureWindowsServiceSessionMintsIndependentTokenDecoupledFromDesktop(t *testing.T) {
	srv := newMockAuthServer(t)
	srv.seedPair("desk-at-1", "desk-rt-1")
	dir := t.TempDir()
	svcPath, _ := installWinServiceSyncTestHooks(t, dir)

	c := client.New(srv.srv.URL)
	c.SetSession("desk-at-1", "desk-rt-1", time.Now().Add(15*time.Minute))
	a := &app{client: c}

	deskSess := sessionstore.Session{
		AccessToken:     "desk-at-1",
		RefreshToken:    "desk-rt-1",
		AccessExpiresAt: time.Now().Add(15 * time.Minute),
	}
	if err := a.ensureWindowsServiceSession(context.Background(), deskSess, false, true); err != nil {
		t.Fatalf("ensureWindowsServiceSession: %v", err)
	}
	svcSess, err := sessionstore.LoadSession(svcPath)
	if err != nil {
		t.Fatalf("load service session: %v", err)
	}
	if !svcSess.Independent {
		t.Fatal("expected service-session.json to be marked Independent=true")
	}
	if svcSess.RefreshToken == "" || svcSess.RefreshToken == "desk-rt-1" {
		t.Fatalf("service refresh token %q must differ from desktop refresh token desk-rt-1", svcSess.RefreshToken)
	}

	// Desktop rotates its own refresh token and checks routine sync (force=false):
	// independent service-session.json must stay intact without extra /agent-session calls.
	beforeCalls := srv.agentSessionCalls.Load()
	c.SetSession("", "desk-rt-1", time.Time{})
	if err := a.refreshAccessToken(context.Background()); err != nil {
		t.Fatalf("desktop refreshAccessToken: %v", err)
	}
	_, newDeskRT, _ := c.Session()
	if newDeskRT == "desk-rt-1" || newDeskRT == svcSess.RefreshToken {
		t.Fatalf("expected rotated desktop token distinct from service token, got %q", newDeskRT)
	}
	if err := a.ensureWindowsServiceSession(context.Background(), sessionstore.Session{RefreshToken: newDeskRT}, false, false); err != nil {
		t.Fatalf("routine post-refresh sync: %v", err)
	}
	if got := srv.agentSessionCalls.Load(); got != beforeCalls {
		t.Fatalf("routine desktop refresh triggered %d unexpected /agent-session calls", got-beforeCalls)
	}
	svcAfter, err := sessionstore.LoadSession(svcPath)
	if err != nil {
		t.Fatal(err)
	}
	if svcAfter.RefreshToken != svcSess.RefreshToken {
		t.Fatalf("routine desktop refresh altered service refresh token: got %q, want %q", svcAfter.RefreshToken, svcSess.RefreshToken)
	}

	// Verify the independent service token still refreshes cleanly on server!
	svcClient := client.New(srv.srv.URL)
	svcClient.SetSession("", svcAfter.RefreshToken, time.Time{})
	if err := svcClient.Refresh(context.Background()); err != nil {
		t.Fatalf("service independent refresh failed after desktop rotation: %v", err)
	}
}

func TestEnsureWindowsServiceSessionUpgradesLegacySharedClearsAuthExpiredAndFallsBackOn404(t *testing.T) {
	srv := newMockAuthServer(t)
	srv.seedPair("desk-at-1", "desk-rt-1")
	dir := t.TempDir()
	svcPath, statusPath := installWinServiceSyncTestHooks(t, dir)

	// Legacy shared non-independent service session + expired auth status marker.
	legacy := sessionstore.Session{
		AccessToken:     "desk-at-1",
		RefreshToken:    "desk-rt-1",
		AccessExpiresAt: time.Now().Add(15 * time.Minute),
		Independent:     false,
	}
	if err := sessionstore.SaveSession(svcPath, legacy); err != nil {
		t.Fatal(err)
	}
	if err := winlock.WriteServiceAuthStatus(statusPath, svcPath, "agent session expired (401)"); err != nil {
		t.Fatal(err)
	}

	c := client.New(srv.srv.URL)
	c.SetSession("desk-at-1", "desk-rt-1", time.Now().Add(15*time.Minute))
	a := &app{client: c}
	if !a.windowsServiceSessionNeedsSync() || !a.getWinServiceAuthExpired() {
		t.Fatal("expected legacy shared + authExpired service session to report needsSync & authExpired")
	}

	// Inject ACL error first to confirm winServiceSyncErr is surfaced cleanly.
	saveServiceSessionFn = func(_ string, _ sessionstore.Session) error {
		return os.ErrPermission
	}
	err := a.ensureWindowsServiceSession(context.Background(), legacy, false, true)
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected ErrPermission, got %v", err)
	}
	if a.getWinServiceSyncErr() == "" {
		t.Fatal("expected getWinServiceSyncErr to capture write error")
	}

	// Restore writable saveServiceSessionFn and verify recovery clears error + authExpired.
	saveServiceSessionFn = sessionstore.SaveSession
	if err := a.ensureWindowsServiceSession(context.Background(), legacy, false, true); err != nil {
		t.Fatalf("recovery sync: %v", err)
	}
	if a.getWinServiceSyncErr() != "" || a.getWinServiceAuthExpired() {
		t.Fatalf("expected cleared syncErr=%q authExpired=%v", a.getWinServiceSyncErr(), a.getWinServiceAuthExpired())
	}
	upgraded, err := sessionstore.LoadSession(svcPath)
	if err != nil || !upgraded.Independent {
		t.Fatalf("expected upgraded independent session, got %+v (err=%v)", upgraded, err)
	}
	if _, expired := winlock.ReadServiceAuthStatusForSession(statusPath, svcPath); expired {
		t.Fatal("expected service-auth-status.json cleared after sync")
	}

	// Test smooth 404 compatibility fallback on legacy server when force=true.
	srv.agentSessionDisabled.Store(true)
	if err := a.ensureWindowsServiceSession(context.Background(), legacy, true, false); err != nil {
		t.Fatalf("404 fallback sync failed: %v", err)
	}
	fallenBack, err := sessionstore.LoadSession(svcPath)
	if err != nil {
		t.Fatal(err)
	}
	if fallenBack.Independent || fallenBack.RefreshToken != "desk-rt-1" {
		t.Fatalf("expected non-independent shared fallback on 404 server, got %+v", fallenBack)
	}
}

func TestRestoreSavedSessionDecouplesIndependentServiceSession(t *testing.T) {
	srv := newMockAuthServer(t)
	srv.seedPair("desk-at-old", "desk-rt-1")
	srv.seedPair("svc-at-1", "svc-rt-1")
	dir := t.TempDir()
	svcPath, _ := installWinServiceSyncTestHooks(t, dir)

	svcSess := sessionstore.Session{
		AccessToken:     "svc-at-1",
		RefreshToken:    "svc-rt-1",
		AccessExpiresAt: time.Now().Add(15 * time.Minute),
		Independent:     true,
	}
	if err := sessionstore.SaveSession(svcPath, svcSess); err != nil {
		t.Fatal(err)
	}

	a := &app{
		client: client.New(srv.srv.URL),
		siblingSessionLoader: func() (sessionstore.Session, bool) {
			s, err := sessionstore.LoadSession(svcPath)
			return s, err == nil && s.RefreshToken != ""
		},
	}

	// Case 1: Desktop has its own refresh token with expired access token;
	// restoreSavedSession must refresh Desktop's token and NEVER consume svc-rt-1.
	_, err := a.restoreSavedSession(context.Background(), sessionstore.Session{RefreshToken: "desk-rt-1"})
	if err != nil {
		t.Fatalf("restoreSavedSession own refresh: %v", err)
	}
	if !srv.isRefreshValid("svc-rt-1") {
		t.Fatal("restoreSavedSession consumed independent service refresh token svc-rt-1")
	}

	// Case 2: Desktop session.json is missing; loadInitialRestoreSession returns
	// independent service session -> restoreSavedSession mints a new Desktop
	// session from svc-at-1 via /agent-session without consuming svc-rt-1.
	_ = sessionstore.Clear(sessionPath())
	initial, ok := a.loadInitialRestoreSession()
	if !ok || !initial.Independent {
		t.Fatalf("expected loadInitialRestoreSession to fall back to independent sibling, got %+v (ok=%v)", initial, ok)
	}
	if _, err := a.restoreSavedSession(context.Background(), initial); err != nil {
		t.Fatalf("restoreSavedSession from independent sibling: %v", err)
	}
	if !srv.isRefreshValid("svc-rt-1") {
		t.Fatal("recovering Desktop from independent sibling with valid access token consumed svc-rt-1")
	}
	_, recoveredDeskRT, _ := a.client.Session()
	if recoveredDeskRT == "" || recoveredDeskRT == "svc-rt-1" {
		t.Fatalf("expected independent recovered desktop refresh token, got %q", recoveredDeskRT)
	}
}

func TestSignOutRevokesBothDesktopAndIndependentServiceSessions(t *testing.T) {
	srv := newMockAuthServer(t)
	srv.seedPair("desk-at", "desk-rt")
	srv.seedPair("svc-at", "svc-rt")
	dir := t.TempDir()
	svcPath, statusPath := installWinServiceSyncTestHooks(t, dir)

	if err := sessionstore.SaveSession(sessionPath(), sessionstore.Session{AccessToken: "desk-at", RefreshToken: "desk-rt"}); err != nil {
		t.Fatal(err)
	}
	if err := sessionstore.SaveSession(svcPath, sessionstore.Session{AccessToken: "svc-at", RefreshToken: "svc-rt", Independent: true}); err != nil {
		t.Fatal(err)
	}
	if err := winlock.WriteServiceAuthStatus(statusPath, svcPath, "expired"); err != nil {
		t.Fatal(err)
	}

	c := client.New(srv.srv.URL)
	c.SetSession("desk-at", "desk-rt", time.Now().Add(15*time.Minute))
	a := &app{
		client: c,
		user:   client.User{ID: "u-1", Email: "owner@example.com"},
	}
	a.setWinServiceSyncErr(errors.New("old sync err"))
	a.setWinServiceAuthExpired(true)

	a.signOut()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rev := srv.revokedSet()
		if rev["desk-rt"] && rev["svc-rt"] {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	rev := srv.revokedSet()
	if !rev["desk-rt"] || !rev["svc-rt"] {
		t.Fatalf("expected signOut to revoke both desk-rt and svc-rt, revoked=%v", rev)
	}
	if _, err := os.Stat(svcPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected service-session.json cleared, stat err=%v", err)
	}
	if _, err := os.Stat(statusPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected service-auth-status.json cleared, stat err=%v", err)
	}
	if a.getWinServiceSyncErr() != "" || a.getWinServiceAuthExpired() {
		t.Fatalf("expected in-memory sync/auth status cleared, got err=%q expired=%v", a.getWinServiceSyncErr(), a.getWinServiceAuthExpired())
	}
}

func TestEnsureWindowsServiceSessionForceRefreshesOn401AndNeverFallsBackToSharedOnRefreshError(t *testing.T) {
	srv := newMockAuthServer(t)
	// Access token is revoked on server (not in activeAccess), even though its
	// local AccessExpiresAt is still in the future; refresh token is valid.
	srv.mu.Lock()
	srv.activeRefresh["desk-rt-valid"] = true
	srv.mu.Unlock()
	dir := t.TempDir()
	svcPath, _ := installWinServiceSyncTestHooks(t, dir)

	c := client.New(srv.srv.URL)
	c.SetSession("revoked-at", "desk-rt-valid", time.Now().Add(10*time.Minute))
	a := &app{client: c}

	if err := a.ensureWindowsServiceSession(context.Background(), sessionstore.Session{}, false, true); err != nil {
		t.Fatalf("expected force refresh retry to mint independent session, got %v", err)
	}
	svcSess, err := sessionstore.LoadSession(svcPath)
	if err != nil {
		t.Fatalf("load service session: %v", err)
	}
	if !svcSess.Independent || svcSess.RefreshToken == "" {
		t.Fatalf("expected independent service session after 401 retry, got %+v", svcSess)
	}
	_, deskRT, _ := c.Session()
	if svcSess.RefreshToken == deskRT {
		t.Fatalf("service refresh token %q must differ from refreshed desktop token %q", svcSess.RefreshToken, deskRT)
	}

	// If desktop refresh itself fails while access token is empty, ensure we
	// return an error and NEVER silently fall back to writing a non-independent
	// shared session on a modern server.
	// Invalidate the previously issued service credentials on the mock server so
	// independent sibling-session recovery cannot mask this desktop failure.
	srv.mu.Lock()
	delete(srv.activeAccess, svcSess.AccessToken)
	delete(srv.activeRefresh, svcSess.RefreshToken)
	srv.mu.Unlock()
	_ = sessionstore.Clear(sessionPath())
	c2 := client.New(srv.srv.URL)
	c2.SetSession("", "dead-rt", time.Time{})
	a2 := &app{client: c2}
	err = a2.ensureWindowsServiceSession(context.Background(), sessionstore.Session{RefreshToken: "dead-rt"}, true, true)
	if err == nil {
		t.Fatal("expected error when desktop refresh fails with no valid access token")
	}
	svcAfterFail, loadErr := sessionstore.LoadSession(svcPath)
	if loadErr != nil {
		t.Fatalf("load service session after failed refresh: %v", loadErr)
	}
	if !svcAfterFail.Independent || svcAfterFail.RefreshToken != svcSess.RefreshToken {
		t.Fatalf("failed refresh must not overwrite existing independent service session; got %+v", svcAfterFail)
	}
}
