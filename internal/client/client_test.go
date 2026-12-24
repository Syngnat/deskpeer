package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoginMeICEAndTokens(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "test@example.com" || body["password"] != "password123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_credentials","message":"bad"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1",
			"user": map[string]string{"id": "u1", "email": "test@example.com", "role": "user"},
		})
	})
	mux.HandleFunc("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "u1", "email": "test@example.com", "role": "user"})
	})
	mux.HandleFunc("GET /api/v1/ice", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(ICECredentials{
			URLs: []string{"turn:turn.syngnat.top:3478?transport=udp"}, Username: "1800000000:u1", Credential: "secret", ExpiresAt: 1800000000,
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	c := New(ts.URL)
	user, err := c.Login(context.Background(), "test@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "u1" || c.AccessToken() != "access-1" {
		t.Fatalf("user=%#v token=%q", user, c.AccessToken())
	}
	access, refresh := c.Tokens()
	if access != "access-1" || refresh != "refresh-1" {
		t.Fatalf("tokens = %q %q", access, refresh)
	}
	me, err := c.Me(context.Background())
	if err != nil || me.Email != "test@example.com" {
		t.Fatalf("me=%#v err=%v", me, err)
	}
	ice, err := c.ICE(context.Background())
	if err != nil || ice.Username == "" || len(ice.URLs) == 0 {
		t.Fatalf("ice=%#v err=%v", ice, err)
	}
}

func TestRegisterSetsTokens(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/auth/register" {
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "new@example.com" || body["password"] != "a-strong-password" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-new", "refresh_token": "refresh-new",
			"user": map[string]string{"id": "u2", "email": "new@example.com", "role": "user"},
		})
	}))
	defer ts.Close()

	c := New(ts.URL)
	user, err := c.Register(context.Background(), "new@example.com", "a-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	access, refresh := c.Tokens()
	if user.ID != "u2" || access != "access-new" || refresh != "refresh-new" {
		t.Fatalf("user=%#v tokens=%q %q", user, access, refresh)
	}
}
func TestGuestJoinAndGuestEndpoints(t *testing.T) {
	var joinSeen, iceSeen bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/guest/join", func(w http.ResponseWriter, r *http.Request) {
		joinSeen = true
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Fatalf("guest join sent authorization: %q", auth)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["code"] != "123 456 789" {
			t.Fatalf("guest code = %q", body["code"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_id": "guest-1", "token": "guest-token", "expires_at": 1800000000,
			"target": map[string]string{"id": "target-1", "name": "Office PC", "platform": "windows", "role": "target"},
		})
	})
	mux.HandleFunc("GET /api/v1/guest/ice", func(w http.ResponseWriter, r *http.Request) {
		iceSeen = true
		if got := r.Header.Get("Authorization"); got != "Bearer guest-token" {
			t.Fatalf("guest ICE authorization = %q", got)
		}
		_ = json.NewEncoder(w).Encode(ICECredentials{URLs: []string{"turn:turn.example:3478"}, Username: "guest", Credential: "secret"})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	c := New(ts.URL)
	joined, err := c.JoinGuest(context.Background(), "123 456 789")
	if err != nil {
		t.Fatal(err)
	}
	if !joinSeen || joined.DeviceID != "guest-1" || joined.Target.ID != "target-1" {
		t.Fatalf("join=%#v seen=%v", joined, joinSeen)
	}
	if c.AccessToken() != "guest-token" || !c.GuestSignal() {
		t.Fatalf("guest token=%q guest=%v", c.AccessToken(), c.GuestSignal())
	}
	if _, refresh := c.Tokens(); refresh != "" {
		t.Fatalf("guest refresh token = %q", refresh)
	}
	if _, err := c.ICE(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !iceSeen {
		t.Fatal("guest ICE endpoint was not used")
	}
	wsURL, err := c.signalURL()
	if err != nil {
		t.Fatal(err)
	}
	if want := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/guest"; wsURL != want {
		t.Fatalf("guest signal URL = %q, want %q", wsURL, want)
	}
}
func TestLoginHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_credentials","message":"bad"}}`))
	}))
	defer ts.Close()

	_, err := New(ts.URL).Login(context.Background(), "x", "y")
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusUnauthorized || httpErr.Code != "invalid_credentials" {
		t.Fatalf("err = %#v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGETRetriesTransportFailureOnce(t *testing.T) {
	var calls int
	c := New("http://deskpeer.test")
	c.SetTokens("access", "refresh")
	c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("stale keep-alive connection")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"devices":[]}`)),
			Request:    req,
		}, nil
	})})

	if _, err := c.ListDevices(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("GET attempts = %d, want 2", calls)
	}
}

func TestPOSTDoesNotRetryTransportFailure(t *testing.T) {
	var calls int
	c := New("http://deskpeer.test")
	c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("offline")
	})})

	if _, err := c.Login(context.Background(), "test@example.com", "password"); err == nil {
		t.Fatal("expected login to fail")
	}
	if calls != 1 {
		t.Fatalf("POST attempts = %d, want 1", calls)
	}
}
func TestSignalURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:8080":           "ws://127.0.0.1:8080/ws",
		"https://signal.syngnat.top:8443": "wss://signal.syngnat.top:8443/ws",
	}
	for in, want := range cases {
		got, err := New(in).signalURL()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestLogoutClearsSignalModesAndTokens(t *testing.T) {
	var seenAuth, seenRefresh string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenRefresh = body["refresh_token"]
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()

	c := New(ts.URL)
	c.SetTokens("access-share", "")
	c.SetShareSignal(true)
	if err := c.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if access, refresh := c.Tokens(); access != "" || refresh != "" {
		t.Fatalf("tokens not cleared: %q %q", access, refresh)
	}
	if c.ShareSignal() || c.GuestSignal() {
		t.Fatalf("signal flags not cleared: share=%v guest=%v", c.ShareSignal(), c.GuestSignal())
	}
	if seenAuth != "Bearer access-share" {
		t.Fatalf("auth = %q, want Bearer access-share", seenAuth)
	}

	c.SetTokens("access-2", "refresh-2")
	c.SetGuestSignal(true)
	_, refresh := c.Tokens()
	c.SetTokens("", "")
	if err := c.LogoutWithToken(context.Background(), refresh); err != nil {
		t.Fatal(err)
	}
	if seenRefresh != "refresh-2" {
		t.Fatalf("refresh = %q, want refresh-2", seenRefresh)
	}
	if c.GuestSignal() || c.ShareSignal() {
		t.Fatalf("signal flags not cleared after LogoutWithToken")
	}
}

func TestLoginClearsShareSignal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "a1", "refresh_token": "r1",
			"user": map[string]string{"id": "u1", "email": "u@example.com", "role": "user"},
		})
	}))
	defer ts.Close()

	c := New(ts.URL)
	c.SetShareSignal(true)
	if _, err := c.Login(context.Background(), "u@example.com", "pw"); err != nil {
		t.Fatal(err)
	}
	if c.ShareSignal() || c.GuestSignal() {
		t.Fatalf("signal modes not cleared on Login: share=%v guest=%v", c.ShareSignal(), c.GuestSignal())
	}
}

func TestCrossOriginRedirectBlocked(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not follow cross-origin redirect")
	}))
	defer other.Close()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/v1/me", http.StatusFound)
	}))
	defer ts.Close()

	c := New(ts.URL)
	c.SetTokens("secret-token", "")
	if _, err := c.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "cross-origin redirect blocked") {
		t.Fatalf("expected cross-origin redirect blocked, got %v", err)
	}
}

func TestDialSignalReturnsHTTPErrorOnUnauthorized(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"expired"}}`))
	}))
	defer ts.Close()

	c := New(ts.URL)
	c.SetTokens("bad-token", "")
	_, err := c.DialSignal(context.Background())
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusUnauthorized || httpErr.Code != "unauthorized" {
		t.Fatalf("err = %#v, want 401 HTTPError", err)
	}
}

func TestParseCloudflareRayPOP(t *testing.T) {
	cases := map[string]string{
		"a64218703bd29afc-AMS":    "AMS",
		" a640c9507c4c66a2-hkg ":  "HKG",
		"8f123456-SIN":            "SIN",
		"":                        "",
		"no-hyphen":               "",
		"abc-123":                 "",
		"abc-ABCD":                "",
		"abc-HK":                  "",
		"abc-":                    "",
	}
	for in, want := range cases {
		if got := ParseCloudflareRayPOP(in); got != want {
			t.Fatalf("ParseCloudflareRayPOP(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPingHealthInfoWarmUpAndEdgePOP(t *testing.T) {
	var calls int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		calls++
		if calls == 1 {
			// Simulate cold TCP+TLS handshake overhead on first request.
			time.Sleep(60 * time.Millisecond)
		} else {
			time.Sleep(5 * time.Millisecond)
		}
		w.Header().Set("CF-Ray", "a64218703bd29afc-AMS")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer ts.Close()

	c := New(ts.URL)
	info, err := c.PingHealthInfo(context.Background(), true, 2)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3 (1 cold + 2 warm)", calls)
	}
	if info.EdgePOP != "AMS" {
		t.Fatalf("EdgePOP = %q, want AMS", info.EdgePOP)
	}
	if info.RTT >= 50*time.Millisecond {
		t.Fatalf("RTT = %v, expected cold 60ms sample to be discarded", info.RTT)
	}
}

func TestNewClientTransportResilienceConfig(t *testing.T) {
	c := New("https://example.com")
	tr, ok := c.http.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", c.http.Transport)
	}
	if tr.IdleConnTimeout != 45*time.Second {
		t.Fatalf("IdleConnTimeout = %v, want 45s", tr.IdleConnTimeout)
	}
	if tr.ResponseHeaderTimeout != 8*time.Second {
		t.Fatalf("ResponseHeaderTimeout = %v, want 8s", tr.ResponseHeaderTimeout)
	}
	if tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout <= 0 || tr.HTTP2.PingTimeout <= 0 {
		t.Fatalf("HTTP2 keepalive config not enabled: %+v", tr.HTTP2)
	}
}

func TestIssueAgentSessionAndRevokeSessionTokensPreserveClientTokens(t *testing.T) {
	wantExp := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	var seenAuth string
	var logoutAuth string
	var logoutRefresh string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/agent-session":
			seenAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":      "agent-access-1",
				"refresh_token":     "agent-refresh-1",
				"token_type":        "Bearer",
				"expires_in":        900,
				"access_expires_at": wantExp.Format(time.RFC3339),
				"user":              map[string]string{"id": "u1", "email": "u@example.com"},
			})
		case "/api/v1/auth/logout":
			logoutAuth = r.Header.Get("Authorization")
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			logoutRefresh = body["refresh_token"]
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	c := New(ts.URL)
	desktopExp := time.Now().UTC().Add(15 * time.Minute)
	c.SetSession("desktop-access", "desktop-refresh", desktopExp)

	agentSess, err := c.IssueAgentSession(context.Background())
	if err != nil {
		t.Fatalf("IssueAgentSession: %v", err)
	}
	if seenAuth != "Bearer desktop-access" {
		t.Fatalf("Authorization = %q, want Bearer desktop-access", seenAuth)
	}
	if agentSess.AccessToken != "agent-access-1" || agentSess.RefreshToken != "agent-refresh-1" || !agentSess.AccessExpiresAt.Equal(wantExp) {
		t.Fatalf("agentSess = %+v", agentSess)
	}
	// Desktop Client's own session tokens must stay intact.
	gotA, gotR, gotExp := c.Session()
	if gotA != "desktop-access" || gotR != "desktop-refresh" || !gotExp.Equal(desktopExp) {
		t.Fatalf("desktop client session mutated: (%q, %q, %v)", gotA, gotR, gotExp)
	}

	if err := c.RevokeSessionTokens(context.Background(), agentSess.AccessToken, agentSess.RefreshToken); err != nil {
		t.Fatalf("RevokeSessionTokens: %v", err)
	}
	if logoutAuth != "Bearer agent-access-1" || logoutRefresh != "agent-refresh-1" {
		t.Fatalf("logout sent auth=%q refresh=%q", logoutAuth, logoutRefresh)
	}
	gotA, gotR, _ = c.Session()
	if gotA != "desktop-access" || gotR != "desktop-refresh" {
		t.Fatalf("desktop client tokens cleared unexpectedly: (%q, %q)", gotA, gotR)
	}
}

func TestRewritePlainICEHostsPreservesCustomTurnNodeCredentials(t *testing.T) {
	in := ICECredentials{
		URLs: []string{"turn:turn.example.com:3478?transport=udp"},
		TurnNodes: []TURNNode{{
			Host:       "turn.example.com",
			Label:      "Shenzhen 200M",
			URLs:       []string{"turn:turn.example.com:3478?transport=udp"},
			MaxKbps:    200_000,
			Username:   "custom-user",
			Credential: "custom-secret",
			Custom:     true,
		}},
	}
	got := OverrideTurnIP(in, "47.112.134.33")
	if len(got.TurnNodes) != 1 {
		t.Fatalf("TurnNodes len = %d, want 1", len(got.TurnNodes))
	}
	n := got.TurnNodes[0]
	if n.Host != "47.112.134.33" || n.Username != "custom-user" || n.Credential != "custom-secret" || !n.Custom || n.MaxKbps != 200_000 {
		t.Fatalf("rewritten TURNNode dropped metadata: %+v", n)
	}
}

func TestRepairFakeTurnDNSRunsConcurrently(t *testing.T) {
	creds := ICECredentials{
		URLs: []string{
			"turn:a.turn.example:3478?transport=udp",
			"turn:b.turn.example:3478?transport=udp",
			"turn:c.turn.example:3478?transport=udp",
		},
	}
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	_ = repairFakeTurnDNS(creds, func(host string) ([]net.IP, error) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		inFlight.Add(-1)
		return []net.IP{net.ParseIP("47.112.134.33")}, nil
	})
	if maxInFlight.Load() < 2 {
		t.Fatalf("repairFakeTurnDNS max concurrent lookups = %d, want >= 2", maxInFlight.Load())
	}
}
