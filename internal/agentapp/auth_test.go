package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/sessionstore"
)

func TestICECredentialsRefreshesAuthBeforeRequest(t *testing.T) {
	ensured := false
	a := &agent{
		ensureAuth: func(context.Context) error {
			ensured = true
			return errors.New("expired")
		},
	}
	if _, err := a.iceCredentials(context.Background()); err == nil {
		t.Fatal("iceCredentials ignored ensureAuth failure")
	}
	if !ensured {
		t.Fatal("iceCredentials did not refresh auth first")
	}
}

func TestICECredentialsRetriesAfterUnauthorized(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/ice" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh-token" {
			http.Error(w, `{"code":"unauthorized","message":"expired"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"urls":["stun:turn.example:3478"],"username":"user","credential":"pass","expires_at":4102444800}`))
	}))
	t.Cleanup(server.Close)

	c := client.New(server.URL)
	c.SetTokens("stale-token", "refresh-token")
	refreshed := false
	ensureCalls := 0
	a := &agent{
		client: c,
		ensureAuth: func(context.Context) error {
			ensureCalls++
			return nil
		},
		refreshAuth: func(context.Context, bool) error {
			refreshed = true
			c.SetTokens("fresh-token", "refresh-token")
			return nil
		},
	}
	creds, err := a.iceCredentials(context.Background())
	if err != nil {
		t.Fatalf("iceCredentials: %v", err)
	}
	if !refreshed || ensureCalls != 1 {
		t.Fatalf("refresh=%v ensureCalls=%d", refreshed, ensureCalls)
	}
	if requests != 2 {
		t.Fatalf("ICE requests = %d, want 2", requests)
	}
	if len(creds.URLs) != 1 || creds.URLs[0] != "stun:turn.example:3478" {
		t.Fatalf("credentials = %+v", creds)
	}
}

func TestRefreshAgentSessionAdoptsFreshDiskAccessTokenWithoutRotating(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "session.json")
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{
		AccessToken:     "disk-access",
		RefreshToken:    "disk-refresh",
		AccessExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	var refreshCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			refreshCalls.Add(1)
			http.Error(w, "must not rotate valid sibling session", http.StatusInternalServerError)
		case "/api/v1/me":
			if got := r.Header.Get("Authorization"); got != "Bearer disk-access" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "u-1", "email": "a@example.com"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	c := client.New(server.URL)
	c.SetSession("stale-access", "old-refresh", time.Now().UTC().Add(-time.Minute))
	var mu sync.Mutex
	if err := refreshAgentSession(context.Background(), c, &mu, sessionPath, true, "", "", nil, time.Millisecond); err != nil {
		t.Fatalf("refreshAgentSession: %v", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("refresh calls = %d, want 0", refreshCalls.Load())
	}
	if got := c.AccessToken(); got != "disk-access" {
		t.Fatalf("access token = %q, want disk-access", got)
	}
}

func TestRefreshAgentSessionWaitsForSiblingTokenWriteAfterUnauthorized(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "session.json")
	if err := sessionstore.SaveSession(sessionPath, sessionstore.Session{
		RefreshToken: "old-refresh",
	}); err != nil {
		t.Fatal(err)
	}

	var refreshCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			refreshCalls.Add(1)
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["refresh_token"] == "old-refresh" {
				go func() {
					time.Sleep(10 * time.Millisecond)
					_ = sessionstore.SaveSession(sessionPath, sessionstore.Session{
						AccessToken:     "sibling-access",
						RefreshToken:    "sibling-refresh",
						AccessExpiresAt: time.Now().UTC().Add(10 * time.Minute),
					})
				}()
				http.Error(w, `{"code":"invalid_refresh_token","message":"rotated"}`, http.StatusUnauthorized)
				return
			}
			http.Error(w, "unexpected refresh token", http.StatusUnauthorized)
		case "/api/v1/me":
			if got := r.Header.Get("Authorization"); got != "Bearer sibling-access" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "u-1", "email": "a@example.com"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	c := client.New(server.URL)
	c.SetSession("stale-access", "old-refresh", time.Now().UTC().Add(-time.Minute))
	var mu sync.Mutex
	if err := refreshAgentSession(context.Background(), c, &mu, sessionPath, true, "", "", nil, 250*time.Millisecond); err != nil {
		t.Fatalf("refreshAgentSession: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls.Load())
	}
	if got := c.AccessToken(); got != "sibling-access" {
		t.Fatalf("access token = %q, want sibling-access", got)
	}
}
