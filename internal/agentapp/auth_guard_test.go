package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/winlock"
)

func TestAgentAuthFailureGuardResetsOnDiskChangeAndTransientErrors(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{RefreshToken: "r1"}); err != nil {
		t.Fatal(err)
	}

	g := newAgentAuthFailureGuard(3)
	authErr := &client.HTTPError{Status: http.StatusUnauthorized, Code: "invalid_refresh_token"}

	if exit, n := g.RecordFailure(authErr, sessionPath); exit || n != 1 {
		t.Fatalf("failure 1 = (%v, %d), want (false, 1)", exit, n)
	}
	if exit, n := g.RecordFailure(authErr, sessionPath); exit || n != 2 {
		t.Fatalf("failure 2 = (%v, %d), want (false, 2)", exit, n)
	}

	// Updating disk sessionPath must reset the streak so a newly written file gets a fresh 3-attempt budget.
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{RefreshToken: "r2"}); err != nil {
		t.Fatal(err)
	}
	if exit, n := g.RecordFailure(errAgentSessionExpired, sessionPath); exit || n != 1 {
		t.Fatalf("failure after disk update = (%v, %d), want (false, 1)", exit, n)
	}
	if exit, n := g.RecordFailure(errAgentSessionExpired, sessionPath); exit || n != 2 {
		t.Fatalf("failure 2 on r2 = (%v, %d), want (false, 2)", exit, n)
	}

	// Transient non-401 failure (network/5xx) must reset consecutive permanent 401 streak.
	if exit, n := g.RecordFailure(errors.New("dial tcp timeout"), sessionPath); exit || n != 0 {
		t.Fatalf("transient failure = (%v, %d), want (false, 0)", exit, n)
	}

	// Three consecutive 401s with unchanged disk sessionPath must trigger exit.
	for i := 1; i <= 2; i++ {
		if exit, n := g.RecordFailure(authErr, sessionPath); exit || n != i {
			t.Fatalf("streak %d = (%v, %d), want (false, %d)", i, exit, n, i)
		}
	}
	if exit, n := g.RecordFailure(errAgentSessionExpired, sessionPath); !exit || n != 3 {
		t.Fatalf("streak 3 = (%v, %d), want (true, 3)", exit, n)
	}
}

func TestRefreshAgentSessionDistinguishesTransientErrorsFromPermanent401(t *testing.T) {
	t.Run("http_500_is_not_permanent_401", func(t *testing.T) {
		sessionPath := filepath.Join(t.TempDir(), "session.json")
		if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{RefreshToken: "r1"}); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream overloaded", http.StatusInternalServerError)
		}))
		defer srv.Close()

		c := client.New(srv.URL)
		c.SetTokens("", "r1")
		var mu sync.Mutex
		err := refreshAgentSession(context.Background(), c, &mu, sessionPath, true, "", "", nil, time.Millisecond)
		if err == nil {
			t.Fatal("expected error on 500")
		}
		if isAgentPermanentAuthError(err) {
			t.Fatalf("500 error falsely classified as permanent auth error: %v", err)
		}
	})

	t.Run("http_401_wraps_errAgentSessionExpired_and_http_error", func(t *testing.T) {
		sessionPath := filepath.Join(t.TempDir(), "session.json")
		if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{RefreshToken: "r1"}); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_refresh_token","message":"expired"}}`))
		}))
		defer srv.Close()

		c := client.New(srv.URL)
		c.SetTokens("", "r1")
		var mu sync.Mutex
		err := refreshAgentSession(context.Background(), c, &mu, sessionPath, true, "", "", nil, time.Millisecond)
		if !errors.Is(err, errAgentSessionExpired) || !agentAuthInvalid(err) || !isAgentPermanentAuthError(err) {
			t.Fatalf("expected wrapped errAgentSessionExpired + 401, got %v", err)
		}
	})
}

func TestRunAccountSignalLoopReleasesLockAndExitsOnConsecutive401(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	statusPath := filepath.Join(dir, "service-auth-status.json")
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{
		RefreshToken: "dead-refresh-r1",
		Independent:  true,
	}); err != nil {
		t.Fatal(err)
	}

	prevSys := agentIsRunningAsSystemFn
	prevHeal := healServiceDataDirForSystemFn
	prevStatusFn := serviceAuthStatusPathFn
	agentIsRunningAsSystemFn = func() bool { return true }
	healServiceDataDirForSystemFn = func(*slog.Logger) {}
	serviceAuthStatusPathFn = func() string { return statusPath }
	t.Cleanup(func() {
		agentIsRunningAsSystemFn = prevSys
		healServiceDataDirForSystemFn = prevHeal
		serviceAuthStatusPathFn = prevStatusFn
	})

	releaseLock, err := acquireInstanceLockWithMode(idPath, replaceLockModeForce, nil)
	if err != nil {
		t.Fatalf("acquireInstanceLockWithMode: %v", err)
	}
	lockReleased := false
	defer func() {
		if !lockReleased {
			releaseLock()
		}
	}()

	// Before exit, a user-mode probe (IsSystem=false) cannot steal the LocalSystem lock.
	if err := probeInstanceLock(instanceLockPath(idPath), replaceLockModeStale, instanceLockMeta{PID: 999999, IsSystem: false}); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("expected user-mode probe to be blocked while system lock held, got %v", err)
	}

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/refresh" {
			refreshCalls.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_refresh_token","message":"token revoked"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := client.New(srv.URL)
	c.SetSession("", "dead-refresh-r1", time.Time{})
	var refreshMu sync.Mutex
	authGuard := newAgentAuthFailureGuard(agentMaxConsecutiveAuthFailures)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runErr := func() error {
		defer func() {
			releaseLock()
			lockReleased = true
		}()
		return runAccountSignalLoop(accountSignalLoopConfig{
			ctx:         ctx,
			sessionPath: sessionPath,
			ensureAuth: func(callCtx context.Context) error {
				return refreshAgentSessionWithHooks(callCtx, c, &refreshMu, sessionPath, false, "", "", nil, time.Millisecond, nil, nil)
			},
			refreshAuth: func(callCtx context.Context, force bool) error {
				return refreshAgentSessionWithHooks(callCtx, c, &refreshMu, sessionPath, force, "", "", nil, time.Millisecond, nil, nil)
			},
			dialSignal: c.DialSignal,
			sendHello:  func(context.Context, *client.SignalConn) error { return nil },
			listen:     func(context.Context, *client.SignalConn) error { return nil },
			authGuard:  authGuard,
			onAuthExpired: func(error) {
				cancel()
			},
			logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			initialBackoff: 5 * time.Millisecond,
			maxBackoff:     10 * time.Millisecond,
		})
	}()

	if !errors.Is(runErr, errAgentAuthExit) {
		t.Fatalf("runAccountSignalLoop err = %v, want errAgentAuthExit", runErr)
	}
	if calls := refreshCalls.Load(); calls != 3 {
		t.Fatalf("refresh calls = %d, want exactly 3", calls)
	}

	// Lock MUST now be released so fallback user-mode agent can acquire it without exit_code=3!
	if err := probeInstanceLock(instanceLockPath(idPath), replaceLockModeStale, instanceLockMeta{PID: 999999, IsSystem: false}); err != nil {
		t.Fatalf("expected instance lock released after 401 exit, probe err = %v", err)
	}
	fallbackRelease, err := acquireInstanceLockWithMode(idPath, replaceLockModeStale, nil)
	if err != nil {
		t.Fatalf("expected fallback agent to acquire released lock, got %v", err)
	}
	fallbackRelease()

	// Auth status marker must record auth_expired=true for host_health visibility.
	st, expired := winlock.ReadServiceAuthStatusForSession(statusPath, sessionPath)
	if !expired || !st.AuthExpired || st.SessionFP == "" {
		t.Fatalf("ReadServiceAuthStatusForSession = (%+v, %v), want expired", st, expired)
	}
}

func TestRunAccountSignalLoopRecoversWhenSessionUpdatedBeforeThird401(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "service-session.json")
	statusPath := filepath.Join(dir, "service-auth-status.json")
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{
		RefreshToken: "stale-r1",
		Independent:  true,
	}); err != nil {
		t.Fatal(err)
	}

	prevSys := agentIsRunningAsSystemFn
	prevHeal := healServiceDataDirForSystemFn
	prevStatusFn := serviceAuthStatusPathFn
	agentIsRunningAsSystemFn = func() bool { return true }
	healServiceDataDirForSystemFn = func(*slog.Logger) {}
	serviceAuthStatusPathFn = func() string { return statusPath }
	t.Cleanup(func() {
		agentIsRunningAsSystemFn = prevSys
		healServiceDataDirForSystemFn = prevHeal
		serviceAuthStatusPathFn = prevStatusFn
	})

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			n := refreshCalls.Add(1)
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["refresh_token"] == "fresh-r2" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "fresh-access-2",
					"refresh_token": "fresh-r3",
					"expires_in":    900,
				})
				return
			}
			if n == 2 {
				// Simulate Desktop syncing a fresh independent session right after the 2nd 401.
				_ = sessionstore.SaveSession(sessionPath, sessionstore.Session{
					AccessToken:     "fresh-access-2",
					RefreshToken:    "fresh-r2",
					AccessExpiresAt: time.Now().UTC().Add(10 * time.Minute),
					Independent:     true,
				})
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_refresh_token","message":"stale"}}`))
		case "/api/v1/me":
			if r.Header.Get("Authorization") == "Bearer fresh-access-2" {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "u-1", "email": "u@example.com"})
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := client.New(srv.URL)
	c.SetSession("", "stale-r1", time.Time{})
	var refreshMu sync.Mutex
	var independent atomic.Bool
	independent.Store(true)
	authGuard := newAgentAuthFailureGuard(agentMaxConsecutiveAuthFailures)
	connectedCh := make(chan struct{}, 1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := runAccountSignalLoop(accountSignalLoopConfig{
		ctx:         ctx,
		sessionPath: sessionPath,
		ensureAuth: func(callCtx context.Context) error {
			return refreshAgentSessionWithHooks(callCtx, c, &refreshMu, sessionPath, false, "", "", func() {
				a, r, exp := c.Session()
				_ = sessionstore.SaveSession(sessionPath, sessionstore.Session{
					AccessToken:     a,
					RefreshToken:    r,
					AccessExpiresAt: exp,
					Independent:     independent.Load(),
				})
			}, time.Millisecond, func(loaded sessionstore.Session) {
				independent.Store(loaded.Independent)
			}, func() {
				authGuard.RecordSuccess()
				clearServiceAuthExpiredIfSystem()
			})
		},
		refreshAuth: func(callCtx context.Context, force bool) error {
			return refreshAgentSessionWithHooks(callCtx, c, &refreshMu, sessionPath, force, "", "", nil, time.Millisecond, nil, nil)
		},
		dialSignal: func(context.Context) (*client.SignalConn, error) {
			return nil, nil
		},
		sendHello: func(context.Context, *client.SignalConn) error {
			select {
			case connectedCh <- struct{}{}:
			default:
			}
			cancel()
			return nil
		},
		listen:         func(context.Context, *client.SignalConn) error { return nil },
		authGuard:      authGuard,
		initialBackoff: 5 * time.Millisecond,
		maxBackoff:     10 * time.Millisecond,
	})
	if errors.Is(err, errAgentAuthExit) {
		t.Fatalf("loop exited with errAgentAuthExit despite fresh disk session arriving: %v", err)
	}
	select {
	case <-connectedCh:
	default:
		t.Fatal("expected agent to recover and connect after fresh session arrived")
	}
}
