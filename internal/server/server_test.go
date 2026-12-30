package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/auth"
	dpclient "syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/config"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

type testEnv struct {
	t       *testing.T
	store   *store.Store
	server  *Server
	http    *httptest.Server
	user    store.User
	access  string
	refresh string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbPath := t.TempDir() + "/deskpeer.db"
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(context.Background(), "test@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Dev:              true,
		Listen:           "127.0.0.1:0",
		DatabasePath:     dbPath,
		PublicURL:        "http://127.0.0.1",
		TURNSecret:       "test-turn-secret",
		TURNURLs:         []string{"turn:turn.syngnat.top:3478?transport=udp"},
		AccessTTL:        time.Minute,
		RefreshTTL:       time.Hour,
		EnrollmentTTL:    10 * time.Minute,
		TURNTTL:          12 * time.Hour,
		RegistrationOpen: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, st, logger)
	ts := httptest.NewServer(srv.Handler())
	env := &testEnv{t: t, store: st, server: srv, http: ts, user: user}
	t.Cleanup(func() {
		srv.Close()
		ts.Close()
		_ = st.Close()
	})
	return env
}

func (e *testEnv) request(method, path, token string, body any) (int, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.http.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.http.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.StatusCode, data
}

func TestHTTPAuthDevicesICE(t *testing.T) {
	env := newTestEnv(t)

	if status, _ := env.request(http.MethodGet, "/healthz", "", nil); status != http.StatusOK {
		t.Fatalf("health status = %d", status)
	}
	if status, _ := env.request(http.MethodGet, "/api/v1/me", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "wrong password",
	}); status != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", status)
	}

	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "TEST@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, body)
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatal("missing tokens")
	}
	env.access, env.refresh = tokens.AccessToken, tokens.RefreshToken

	if status, body := env.request(http.MethodGet, "/api/v1/me", env.access, nil); status != http.StatusOK {
		t.Fatalf("me status = %d body=%s", status, body)
	}

	status, body = env.request(http.MethodPost, "/api/v1/devices", env.access, createDeviceRequest{
		Name: "Office PC", Platform: "windows", PublicKey: "pub",
	})
	if status != http.StatusCreated {
		t.Fatalf("create device status = %d body=%s", status, body)
	}
	var device deviceJSON
	if err := json.Unmarshal(body, &device); err != nil {
		t.Fatal(err)
	}
	if device.ID == "" {
		t.Fatal("missing device id")
	}
	if device.Role != store.DeviceRoleTarget {
		t.Fatalf("device role = %q", device.Role)
	}

	status, body = env.request(http.MethodGet, "/api/v1/devices", env.access, nil)
	if status != http.StatusOK || !bytes.Contains(body, []byte(device.ID)) {
		t.Fatalf("list devices status=%d body=%s", status, body)
	}

	status, body = env.request(http.MethodGet, "/api/v1/ice", env.access, nil)
	if status != http.StatusOK {
		t.Fatalf("ice status = %d body=%s", status, body)
	}
	var ice iceResponse
	if err := json.Unmarshal(body, &ice); err != nil {
		t.Fatal(err)
	}
	if len(ice.URLs) == 0 || strings.Count(ice.Username, ":") < 2 || ice.Credential == "" {
		t.Fatalf("bad ice response: %#v", ice)
	}
	iceTTL := time.Until(time.Unix(ice.ExpiresAt, 0))
	if iceTTL < 11*time.Hour || iceTTL > 12*time.Hour+time.Minute {
		t.Fatalf("TURN credential TTL is too short for long sessions: %s", iceTTL)
	}
	status, body = env.request(http.MethodGet, "/api/v1/ice", env.access, nil)
	if status != http.StatusOK {
		t.Fatalf("second ice status = %d body=%s", status, body)
	}
	var second iceResponse
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	if second.Username == ice.Username {
		t.Fatal("TURN usernames must be unique per ICE request")
	}

	status, body = env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: env.refresh})
	if status != http.StatusOK {
		t.Fatalf("refresh status = %d body=%s", status, body)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: env.refresh}); status != http.StatusUnauthorized {
		t.Fatalf("old refresh reuse status = %d", status)
	}
}

func TestHTTPRegister(t *testing.T) {
	env := newTestEnv(t)
	status, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "New.User@Example.com", Password: "a-strong-password",
	})
	if status != http.StatusCreated {
		t.Fatalf("register status = %d body=%s", status, body)
	}
	var auth struct {
		AccessToken string `json:"access_token"`
		User        struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &auth); err != nil {
		t.Fatal(err)
	}
	if auth.AccessToken == "" || auth.User.Email != "new.user@example.com" || auth.User.Role != "user" {
		t.Fatalf("unexpected registration response: %#v", auth)
	}
	if status, body := env.request(http.MethodGet, "/api/v1/me", auth.AccessToken, nil); status != http.StatusOK {
		t.Fatalf("registered user me status = %d body=%s", status, body)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "new.user@example.com", Password: "a-strong-password",
	}); status != http.StatusConflict {
		t.Fatalf("duplicate registration status = %d", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "short@example.com", Password: "12345",
	}); status != http.StatusBadRequest {
		t.Fatalf("weak password status = %d", status)
	}
	if status, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "space@example.com", Password: "abc 123",
	}); status != http.StatusBadRequest || !strings.Contains(string(body), `"weak_password"`) || !strings.Contains(strings.ToLower(string(body)), "space") {
		t.Fatalf("space password status=%d body=%s", status, body)
	}
	if status, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "six@example.com", Password: "123456",
	}); status != http.StatusCreated {
		t.Fatalf("6-char register status = %d body=%s", status, body)
	}
	if status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "six@example.com", Password: "123456",
	}); status != http.StatusOK {
		t.Fatalf("6-char login status = %d body=%s", status, body)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "not-an-email", Password: "a-strong-password",
	}); status != http.StatusBadRequest {
		t.Fatalf("invalid email status = %d", status)
	}
}

func TestHTTPLoginAllowsLegacySpacedPassword(t *testing.T) {
	env := newTestEnv(t)
	legacyHash, err := auth.HashSecret("legacy pass 123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.CreateUser(context.Background(), "legacy@example.com", legacyHash, "user"); err != nil {
		t.Fatal(err)
	}
	if status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "legacy@example.com", Password: "legacy pass 123",
	}); status != http.StatusOK {
		t.Fatalf("legacy spaced password login status = %d body=%s", status, body)
	}
}

func TestHTTPRegisterRejectsDisposableEmail(t *testing.T) {
	env := newTestEnv(t)
	for _, email := range []string{"user@mailinator.com", "user@deep.sub.mailinator.com"} {
		status, body := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
			Email: email, Password: "a-strong-password",
		})
		if status != http.StatusBadRequest {
			t.Fatalf("register %q status = %d body=%s", email, status, body)
		}
		var payload struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Error.Code != "disposable_email" {
			t.Fatalf("register %q code = %q body=%s", email, payload.Error.Code, body)
		}
	}
}

func TestHTTPAuthRejectsSQLInjectionPayloads(t *testing.T) {
	env := newTestEnv(t)
	payloads := []string{
		`' OR 1=1 --`,
		`test@example.com' OR '1'='1`,
		`test@example.com'); DROP TABLE users; --`,
	}
	for _, email := range payloads {
		status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
			Email: email, Password: "correct-horse-battery-staple",
		})
		if status != http.StatusBadRequest {
			t.Fatalf("login payload %q status = %d body=%s", email, status, body)
		}

		status, body = env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
			Email: email, Password: "a-strong-password",
		})
		if status != http.StatusBadRequest {
			t.Fatalf("register payload %q status = %d body=%s", email, status, body)
		}
	}

	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("valid account was affected: status = %d body=%s", status, body)
	}
}

func TestHTTPAuthRejectsOversizedCredentials(t *testing.T) {
	env := newTestEnv(t)
	password := strings.Repeat("a", maxAuthPasswordLength+1)

	if status, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: password,
	}); status != http.StatusBadRequest {
		t.Fatalf("oversized login password status = %d", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "new@example.com", Password: password,
	}); status != http.StatusBadRequest {
		t.Fatalf("oversized register password status = %d", status)
	}

	email := strings.Repeat("a", maxAuthEmailLength) + "@example.com"
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: email, Password: "a-strong-password",
	}); status != http.StatusBadRequest {
		t.Fatalf("oversized email status = %d", status)
	}
}

func TestSecurityHeadersForTLS(t *testing.T) {
	handler := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "https://example.test/healthz", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if got := rec.Header().Get("Strict-Transport-Security"); got == "" {
		t.Fatal("missing HSTS header")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
}

func TestHTTPAuthRateLimits(t *testing.T) {
	env := newTestEnv(t)
	env.server.loginLimiter = newAttemptLimiter(1, time.Minute)
	env.server.registerLimiter = newAttemptLimiter(1, time.Minute)

	if status, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "missing@example.com", Password: "wrong password",
	}); status != http.StatusUnauthorized {
		t.Fatalf("first login status = %d", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	}); status != http.StatusTooManyRequests {
		t.Fatalf("rate-limited login status = %d", status)
	}

	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "not-an-email", Password: "a-strong-password",
	}); status != http.StatusBadRequest {
		t.Fatalf("first register status = %d", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/register", "", registerRequest{
		Email: "limited@example.com", Password: "a-strong-password",
	}); status != http.StatusTooManyRequests {
		t.Fatalf("rate-limited register status = %d", status)
	}
}

func TestGuestCodePairingAndSessionRouting(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	target, err := env.store.CreateDevice(ctx, env.user.ID, "Guest Target", "windows", "", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := env.store.CreateDevice(ctx, env.user.ID, "Guest Controller", "windows", "", store.DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	access, _, err := env.store.CreateAuthToken(ctx, env.user.ID, store.TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	status, body := env.request(http.MethodPost, "/api/v1/guest/codes", access, map[string]string{"device_id": controller.ID})
	if status != http.StatusForbidden {
		t.Fatalf("non-target guest code status = %d body=%s", status, body)
	}
	status, body = env.request(http.MethodPost, "/api/v1/guest/codes", access, map[string]string{"device_id": target.ID})
	if status != http.StatusOK {
		t.Fatalf("guest code status = %d body=%s", status, body)
	}
	var issued struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &issued); err != nil {
		t.Fatal(err)
	}
	if issued.Code == "" {
		t.Fatal("missing guest code")
	}

	status, body = env.request(http.MethodPost, "/api/v1/guest/join", "", map[string]string{"code": issued.Code})
	if status != http.StatusOK {
		t.Fatalf("guest join status = %d body=%s", status, body)
	}
	var joined struct {
		DeviceID string `json:"device_id"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(body, &joined); err != nil {
		t.Fatal(err)
	}
	if joined.DeviceID == "" || joined.Token == "" {
		t.Fatalf("bad guest join response: %s", body)
	}
	if status, body := env.request(http.MethodGet, "/api/v1/guest/ice", joined.Token, nil); status != http.StatusOK {
		t.Fatalf("guest ice status = %d body=%s", status, body)
	}

	targetConn := dialWS(t, env.http.URL, access)
	defer targetConn.Close(websocket.StatusNormalClosure, "bye")
	guestConn := dialGuestWS(t, env.http.URL, joined.Token)
	defer guestConn.Close(websocket.StatusNormalClosure, "bye")

	writeEnvelope(t, targetConn, protocol.TypeClientHello, "", target.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Guest Target"})
	readUntilType(t, targetConn, protocol.TypePresenceUpdate, 5*time.Second)
	writeEnvelope(t, guestConn, protocol.TypeClientHello, "", joined.DeviceID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Guest Controller"})

	unattendedID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, unattendedID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{Mode: protocol.SessionModeUnattended})
	rejected := readUntilType(t, guestConn, protocol.TypeError, 5*time.Second)
	if rejected.SessionID != unattendedID {
		t.Fatalf("unexpected guest error: %#v", rejected)
	}

	trustedID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, trustedID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{Mode: protocol.SessionModeTrusted})
	rejected = readUntilType(t, guestConn, protocol.TypeError, 5*time.Second)
	if rejected.SessionID != trustedID {
		t.Fatalf("unexpected trusted guest error: %#v", rejected)
	}

	sessionID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, sessionID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{Mode: "attended"})
	request := readUntilType(t, targetConn, protocol.TypeSessionRequest, 5*time.Second)
	if request.SessionID != sessionID || request.DeviceID != joined.DeviceID || request.TargetDeviceID != target.ID {
		t.Fatalf("bad guest request: %#v", request)
	}

	writeEnvelope(t, targetConn, protocol.TypeSessionAccept, sessionID, target.ID, joined.DeviceID, protocol.SessionAcceptPayload{Accepted: true})
	accepted := readUntilType(t, guestConn, protocol.TypeSessionAccept, 5*time.Second)
	if accepted.SessionID != sessionID || accepted.DeviceID != target.ID {
		t.Fatalf("bad guest accept: %#v", accepted)
	}
}

func TestWebSocketSessionRouting(t *testing.T) {
	env := newTestEnv(t)
	deviceA, err := env.store.CreateDevice(context.Background(), env.user.ID, "Controller", "windows", "", store.DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	deviceB, err := env.store.CreateDevice(context.Background(), env.user.ID, "Target", "windows", "", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := env.store.CreateAuthToken(context.Background(), env.user.ID, store.TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	connA := dialWS(t, env.http.URL, token)
	defer connA.Close(websocket.StatusNormalClosure, "bye")
	connB := dialWS(t, env.http.URL, token)
	defer connB.Close(websocket.StatusNormalClosure, "bye")

	writeEnvelope(t, connA, protocol.TypeClientHello, "", deviceA.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Controller"})
	readUntilType(t, connA, protocol.TypePresenceUpdate, 5*time.Second)
	writeEnvelope(t, connB, protocol.TypeClientHello, "", deviceB.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Target"})
	readUntilType(t, connB, protocol.TypePresenceUpdate, 5*time.Second)

	status, body := env.request(http.MethodGet, "/api/v1/devices", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list devices status = %d body=%s", status, body)
	}
	var listed struct {
		Devices []deviceJSON `json:"devices"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	online := make(map[string]bool, len(listed.Devices))
	for _, item := range listed.Devices {
		online[item.ID] = item.Online
	}
	if !online[deviceA.ID] || !online[deviceB.ID] {
		t.Fatalf("online devices = %#v", online)
	}
	if st, singleBody := env.request(http.MethodGet, "/api/v1/devices/"+deviceB.ID, token, nil); st != http.StatusOK {
		t.Fatalf("get device status = %d body=%s", st, singleBody)
	} else {
		var single deviceJSON
		if err := json.Unmarshal(singleBody, &single); err != nil {
			t.Fatal(err)
		}
		if !single.Online {
			t.Fatalf("expected get device Online=true when connected, got %#v", single)
		}
	}

	sessionID := protocol.NewID()
	writeEnvelope(t, connA, protocol.TypeSessionRequest, sessionID, deviceA.ID, deviceB.ID, protocol.SessionRequestPayload{Mode: protocol.SessionModeTrusted})
	request := readUntilType(t, connB, protocol.TypeSessionRequest, 5*time.Second)
	if request.DeviceID != deviceA.ID || request.SessionID != sessionID {
		t.Fatalf("bad forwarded request: %#v", request)
	}
	var requestPayload protocol.SessionRequestPayload
	if err := request.DecodePayload(&requestPayload); err != nil {
		t.Fatal(err)
	}
	if requestPayload.Mode != protocol.SessionModeTrusted {
		t.Fatalf("forwarded mode = %q", requestPayload.Mode)
	}

	writeEnvelope(t, connB, protocol.TypeSessionAccept, sessionID, deviceB.ID, deviceA.ID, protocol.SessionAcceptPayload{Accepted: true})
	accepted := readUntilType(t, connA, protocol.TypeSessionAccept, 5*time.Second)
	if accepted.DeviceID != deviceB.ID {
		t.Fatalf("bad accepted sender: %#v", accepted)
	}
}

func dialGuestWS(t *testing.T, baseURL, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws/guest"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + token}},
		Subprotocols: []string{"deskpeer.v1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func dialWS(t *testing.T, baseURL, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + token}},
		Subprotocols: []string{"deskpeer.v1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func writeEnvelope(t *testing.T, conn *websocket.Conn, messageType protocol.Type, sessionID, deviceID, targetID string, payload any) {
	t.Helper()
	env, err := protocol.NewEnvelope(messageType, sessionID, deviceID, targetID, payload)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatal(err)
	}
}

func readUntilType(t *testing.T, conn *websocket.Conn, wanted protocol.Type, timeout time.Duration) protocol.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		messageType, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if messageType != websocket.MessageText {
			continue
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			t.Fatal(err)
		}
		if env.Type == wanted {
			return env
		}
	}
}

func TestConcurrentRefreshRotationOnlySucceedsOnce(t *testing.T) {
	env := newTestEnv(t)
	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, body)
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil {
		t.Fatal(err)
	}

	const n = 8
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, _ := env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: tokens.RefreshToken})
			if st == http.StatusOK {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := okCount.Load(); got != 1 {
		t.Fatalf("concurrent refresh succeeded %d times, want 1", got)
	}
}

func TestLogoutRevokesAccessAndRefreshTokens(t *testing.T) {
	env := newTestEnv(t)
	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, body)
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil {
		t.Fatal(err)
	}

	status, _ = env.request(http.MethodPost, "/api/v1/auth/logout", tokens.AccessToken, refreshRequest{
		RefreshToken: tokens.RefreshToken,
	})
	if status != http.StatusNoContent {
		t.Fatalf("logout status = %d", status)
	}
	if status, _ := env.request(http.MethodGet, "/api/v1/me", tokens.AccessToken, nil); status != http.StatusUnauthorized {
		t.Fatalf("revoked access token status = %d, want 401", status)
	}
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: tokens.RefreshToken}); status != http.StatusUnauthorized {
		t.Fatalf("revoked refresh token status = %d, want 401", status)
	}
}

func TestRateLimitNormalizesIPv6Slash64(t *testing.T) {
	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	r1.RemoteAddr = "[2001:db8:abcd:0001::1]:1234"
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "[2001:db8:abcd:0001:ffff:ffff:ffff:ffff]:5678"
	if k1, k2 := rateLimitIP(r1), rateLimitIP(r2); k1 != k2 {
		t.Fatalf("expected same /64 rate limit key, got %q vs %q", k1, k2)
	}
}

func TestDeleteDeviceAndControllerEvictionAndHubSessionCleanup(t *testing.T) {
	env := newTestEnv(t)
	tok, _, err := env.store.CreateAuthToken(context.Background(), env.user.ID, store.TokenAccess, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxDevicesPerUser; i++ {
		role := store.DeviceRoleTarget
		if i < 2 {
			role = store.DeviceRoleController
		}
		if _, err := env.store.CreateDevice(context.Background(), env.user.ID, "dev", "linux", "", role); err != nil {
			t.Fatal(err)
		}
	}

	status, body := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "new-controller", Platform: "android", Role: store.DeviceRoleController,
	})
	if status != http.StatusCreated {
		t.Fatalf("create controller when at cap = %d body=%s, want 201", status, body)
	}
	var created deviceJSON
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}

	delStatus, _ := env.request(http.MethodDelete, "/api/v1/devices/"+created.ID, tok, nil)
	if delStatus != http.StatusOK {
		t.Fatalf("DELETE device status = %d, want 200", delStatus)
	}
	if getStatus, _ := env.request(http.MethodGet, "/api/v1/devices/"+created.ID, tok, nil); getStatus != http.StatusNotFound {
		t.Fatalf("GET after delete status = %d, want 404", getStatus)
	}

	h := newHub()
	first := &client{hub: h, deviceID: "ctrl-1"}
	h.add(first)
	if err := h.addSession("sess-stale", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	h.add(&client{hub: h, deviceID: "ctrl-1"})
	if h.hasSessionFor("ctrl-1") {
		t.Fatal("expected hub.add replacing client to remove stale sessions")
	}
}

func TestReplacedTargetRejectsStaleSessionICE(t *testing.T) {
	env := newTestEnv(t)
	token, _, err := env.store.CreateAuthToken(context.Background(), env.user.ID, store.TokenAccess, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := env.store.CreateDevice(context.Background(), env.user.ID, "Controller", "darwin", "", store.DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	target, err := env.store.CreateDevice(context.Background(), env.user.ID, "Target", "windows", "", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}

	connA := dialWS(t, env.http.URL, token)
	defer connA.Close(websocket.StatusNormalClosure, "bye")
	connB1 := dialWS(t, env.http.URL, token)
	defer connB1.Close(websocket.StatusNormalClosure, "bye")

	writeEnvelope(t, connA, protocol.TypeClientHello, "", controller.ID, "", protocol.ClientHelloPayload{Platform: "darwin", DeviceName: "Controller"})
	readUntilType(t, connA, protocol.TypePresenceUpdate, 5*time.Second)
	writeEnvelope(t, connB1, protocol.TypeClientHello, "", target.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Target"})
	readUntilType(t, connB1, protocol.TypePresenceUpdate, 5*time.Second)
	readUntilType(t, connA, protocol.TypePresenceUpdate, 5*time.Second)

	sessionID := protocol.NewID()
	writeEnvelope(t, connA, protocol.TypeSessionRequest, sessionID, controller.ID, target.ID, protocol.SessionRequestPayload{Mode: protocol.SessionModeTrusted})
	_ = readUntilType(t, connB1, protocol.TypeSessionRequest, 5*time.Second)

	// Connect a second WS for the same target device ID, replacing connB1 and clearing h.sessions.
	b1Closed := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for {
			if _, _, readErr := connB1.Read(ctx); readErr != nil {
				b1Closed <- readErr
				return
			}
		}
	}()
	connB2 := dialWS(t, env.http.URL, token)
	defer connB2.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, connB2, protocol.TypeClientHello, "", target.ID, "", protocol.ClientHelloPayload{Platform: "windows", DeviceName: "Target"})
	_ = readUntilType(t, connB2, protocol.TypePresenceUpdate, 5*time.Second)
	_ = readUntilType(t, connA, protocol.TypePresenceUpdate, 5*time.Second)
	if closeErr := <-b1Closed; websocket.CloseStatus(closeErr) != websocket.StatusPolicyViolation {
		t.Fatalf("replaced target close err = %v, want StatusPolicyViolation", closeErr)
	}

	// Sending signal.ice with explicit TargetDeviceID must be rejected instead of forwarded to connB2.
	writeEnvelope(t, connA, protocol.TypeSignalICE, sessionID, controller.ID, target.ID, protocol.ICEPayload{
		Candidate: "candidate:1 1 udp 1 127.0.0.1 9 typ host",
	})
	errEnv := readUntilType(t, connA, protocol.TypeError, 5*time.Second)
	var errPayload protocol.ErrorPayload
	if err := errEnv.DecodePayload(&errPayload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errPayload.Message, "no longer active") {
		t.Fatalf("unexpected error payload: %#v", errPayload)
	}

	// Sending session.end for a cleared session should succeed silently without reaching connB2.
	writeEnvelope(t, connA, protocol.TypeSessionEnd, sessionID, controller.ID, target.ID, protocol.SessionEndPayload{Reason: "cleanup"})
	writeEnvelope(t, connA, protocol.TypePing, "", controller.ID, "", nil)
	ctxA, cancelA := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelA()
	for {
		mt, data, err := connA.Read(ctxA)
		if err != nil {
			t.Fatal(err)
		}
		if mt != websocket.MessageText {
			continue
		}
		var envMsg protocol.Envelope
		if err := json.Unmarshal(data, &envMsg); err != nil {
			t.Fatal(err)
		}
		if envMsg.Type == protocol.TypeError {
			t.Fatalf("unexpected error after session.end: %s", string(data))
		}
		if envMsg.Type == protocol.TypePong {
			break
		}
	}

	writeEnvelope(t, connB2, protocol.TypePing, "", target.ID, "", nil)
	ctxB, cancelB := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelB()
	for {
		mt, data, err := connB2.Read(ctxB)
		if err != nil {
			t.Fatal(err)
		}
		if mt != websocket.MessageText {
			continue
		}
		var envMsg protocol.Envelope
		if err := json.Unmarshal(data, &envMsg); err != nil {
			t.Fatal(err)
		}
		if envMsg.Type == protocol.TypeSignalICE || envMsg.Type == protocol.TypeSessionEnd {
			t.Fatalf("replacement target unexpectedly received stale session message %s", envMsg.Type)
		}
		if envMsg.Type == protocol.TypePong {
			break
		}
	}
}

func TestPreferencesSyncDevicePatchAndQRAuth(t *testing.T) {
	env := newTestEnv(t)

	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, body)
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
		Preferences struct {
			ThemePreset string `json:"theme_preset"`
		} `json:"preferences"`
	}
	if err := json.Unmarshal(body, &loginResp); err != nil {
		t.Fatal(err)
	}
	if loginResp.AccessToken == "" || loginResp.Preferences.ThemePreset != "12t" {
		t.Fatalf("unexpected login response: %s", string(body))
	}
	tok := loginResp.AccessToken

	status, devBody := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "Pixel-9", Platform: "android", Role: "controller",
	})
	if status != http.StatusCreated {
		t.Fatalf("create controller status = %d body=%s", status, devBody)
	}
	var ctrl deviceJSON
	if err := json.Unmarshal(devBody, &ctrl); err != nil {
		t.Fatal(err)
	}

	status, tgtBody := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "Office-WS", Platform: "windows", PublicKey: "pub-key-1", Role: "target",
	})
	if status != http.StatusCreated {
		t.Fatalf("create target status = %d body=%s", status, tgtBody)
	}
	var tgt deviceJSON
	if err := json.Unmarshal(tgtBody, &tgt); err != nil {
		t.Fatal(err)
	}

	// Default preferences check
	status, prefBody := env.request(http.MethodGet, "/api/v1/account/preferences", tok, nil)
	if status != http.StatusOK {
		t.Fatalf("get prefs status = %d body=%s", status, prefBody)
	}
	var prefOut struct {
		Preferences      store.AccountPreferences `json:"preferences"`
		AvailablePresets []map[string]any         `json:"available_presets"`
	}
	if err := json.Unmarshal(prefBody, &prefOut); err != nil {
		t.Fatal(err)
	}
	if prefOut.Preferences.ThemePreset != "12t" || len(prefOut.AvailablePresets) != 3 {
		t.Fatalf("unexpected default preferences: %+v", prefOut)
	}
	hasMinimal := false
	for _, p := range prefOut.AvailablePresets {
		switch id, _ := p["id"].(string); id {
		case "classic":
			t.Fatalf("retired classic preset must not be advertised in available_presets: %+v", prefOut.AvailablePresets)
		case "minimal":
			hasMinimal = true
		}
	}
	if !hasMinimal {
		t.Fatalf("minimal preset missing from available_presets: %+v", prefOut.AvailablePresets)
	}

	// Connect mobile controller via WS and verify live preferences.update push
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(env.http.URL, "http") + "/ws"
	connMobile, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
		Subprotocols: []string{"deskpeer.v1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer connMobile.Close(websocket.StatusNormalClosure, "")
	writeEnvelope(t, connMobile, protocol.TypeClientHello, "", ctrl.ID, "", protocol.ClientHelloPayload{
		Platform: "android", DeviceName: "Pixel-9",
	})
	// Wait until the server processes client.hello and registers connMobile in the hub.
	writeEnvelope(t, connMobile, protocol.TypePing, "", ctrl.ID, "", nil)
	for {
		mt, data, err := connMobile.Read(ctx)
		if err != nil {
			t.Fatalf("wait for client.hello pong: %v", err)
		}
		if mt != websocket.MessageText {
			continue
		}
		var msg protocol.Envelope
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type == protocol.TypePong {
			break
		}
	}

	// Update preferences via real client.UpdatePreferences with non-empty UpdatedAt
	api := dpclient.New(env.http.URL)
	api.SetTokens(tok, "")
	roundTripPrefs := dpclient.AccountPreferences{
		ThemePreset:           "12t",
		ColorMode:             "light",
		Language:              "en",
		DefaultCodec:          "vp9",
		BitrateCapMbps:        500,
		DefaultTurn:           true,
		AutoLockOnDisconnect:  true,
		DefaultAllowClipboard: true,
		DefaultAllowFiles:     false,
		UpdatedAt:             time.Now().UTC().Format(time.RFC3339),
	}
	if _, err := api.UpdatePreferences(ctx, roundTripPrefs); err != nil {
		t.Fatalf("client.UpdatePreferences failed: %v", err)
	}

	gotPush := false
	for !gotPush {
		mt, data, err := connMobile.Read(ctx)
		if err != nil {
			t.Fatalf("read ws push: %v", err)
		}
		if mt != websocket.MessageText {
			continue
		}
		var msg protocol.Envelope
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type == protocol.TypePreferencesUpdate {
			var p protocol.PreferencesUpdatePayload
			if err := msg.DecodePayload(&p); err != nil {
				t.Fatal(err)
			}
			if p.ThemePreset != "12t" || p.ColorMode != "light" || p.Language != "en" || p.DefaultCodec != "vp9" || p.BitrateCapMbps != 500 || !p.AutoLockOnDisconnect || p.DefaultAllowFiles {
				t.Fatalf("unexpected pushed prefs payload: %+v", p)
			}
			gotPush = true
		}
	}

	// Accept auto midpoint bitrate_cap_mbps = 0, and reject >10000 Mbps with HTTP 400
	autoBitrate := 0
	if st, _ := env.request(http.MethodPut, "/api/v1/account/preferences", tok, updatePreferencesRequest{BitrateCapMbps: &autoBitrate}); st != http.StatusOK {
		t.Fatalf("auto bitrate status = %d, want 200", st)
	}
	n4Preset := "n4"
	if st, _ := env.request(http.MethodPut, "/api/v1/account/preferences", tok, updatePreferencesRequest{ThemePreset: &n4Preset}); st != http.StatusOK {
		t.Fatalf("n4 preset status = %d, want 200", st)
	}
	legacyClassic := "classic"
	if st, body := env.request(http.MethodPut, "/api/v1/account/preferences", tok, updatePreferencesRequest{ThemePreset: &legacyClassic}); st != http.StatusOK {
		t.Fatalf("legacy classic preset status = %d, want 200 (normalized to 12t)", st)
	} else {
		var normOut struct {
			Preferences store.AccountPreferences `json:"preferences"`
		}
		if err := json.Unmarshal(body, &normOut); err != nil || normOut.Preferences.ThemePreset != "12t" {
			t.Fatalf("expected legacy classic preset normalized to 12t, got status=%d body=%s", st, body)
		}
	}
	badPreset := "unknown-preset"
	if st, _ := env.request(http.MethodPut, "/api/v1/account/preferences", tok, updatePreferencesRequest{ThemePreset: &badPreset}); st != http.StatusBadRequest {
		t.Fatalf("unknown preset status = %d, want 400", st)
	}
	badBitrate := 10001
	if st, _ := env.request(http.MethodPut, "/api/v1/account/preferences", tok, updatePreferencesRequest{BitrateCapMbps: &badBitrate}); st != http.StatusBadRequest {
		t.Fatalf("excessive bitrate status = %d, want 400", st)
	}
	// Reject invalid MAC address on device PATCH
	badMAC := "not-a-mac"
	if st, _ := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, tok, updateDeviceRequest{MACAddress: &badMAC}); st != http.StatusBadRequest {
		t.Fatalf("invalid MAC status = %d, want 400", st)
	}
	badCands := []store.MACCandidate{{MAC: "invalid-mac"}}
	if st, _ := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, tok, updateDeviceRequest{MACCandidates: &badCands}); st != http.StatusBadRequest {
		t.Fatalf("invalid mac_candidates status = %d, want 400", st)
	}
	for _, blankName := range []string{"", "   "} {
		n := blankName
		st, body := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, tok, updateDeviceRequest{Name: &n})
		if st != http.StatusBadRequest {
			t.Fatalf("blank device name %q status = %d body=%s, want 400", blankName, st, body)
		}
	}
	if st, getBody := env.request(http.MethodGet, "/api/v1/devices/"+tgt.ID, tok, nil); st != http.StatusOK {
		t.Fatalf("get device after blank name rejection status = %d body=%s", st, getBody)
	} else {
		var afterBlank deviceJSON
		if err := json.Unmarshal(getBody, &afterBlank); err != nil {
			t.Fatal(err)
		}
		if afterBlank.Name != tgt.Name {
			t.Fatalf("blank name rejection mutated device name to %q, want %q", afterBlank.Name, tgt.Name)
		}
	}
	// External device grant alias can still be cleared back to the target's real name via PATCH {"name":""}.
	stReg, regBody := env.request(http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email":    "ext-alias@example.com",
		"password": "password123",
	})
	if stReg != http.StatusCreated {
		t.Fatalf("register ext-alias user status = %d body=%s", stReg, regBody)
	}
	var extAuth struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(regBody, &extAuth); err != nil {
		t.Fatal(err)
	}
	extTok := extAuth.AccessToken
	if st, addBody := env.request(http.MethodPost, "/api/v1/devices/external", extTok, map[string]string{
		"code":  tgt.DeviceCode,
		"alias": "Custom Alias",
	}); st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("add external device status = %d body=%s", st, addBody)
	}
	emptyAlias := ""
	if st, clearBody := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, extTok, updateDeviceRequest{Name: &emptyAlias}); st != http.StatusOK {
		t.Fatalf("clear external alias status = %d body=%s, want 200", st, clearBody)
	} else {
		var cleared deviceJSON
		if err := json.Unmarshal(clearBody, &cleared); err != nil {
			t.Fatal(err)
		}
		if cleared.Name != tgt.Name {
			t.Fatalf("cleared external alias name = %q, want target real name %q", cleared.Name, tgt.Name)
		}
	}
	for _, wantCodec := range []string{"h264", "hevc", "auto", ""} {
		c := wantCodec
		st, patchCodecBody := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, tok, updateDeviceRequest{PreferredCodec: &c})
		if st != http.StatusOK {
			t.Fatalf("patch preferred_codec=%q status = %d body=%s", wantCodec, st, patchCodecBody)
		}
		st, getBody := env.request(http.MethodGet, "/api/v1/devices/"+tgt.ID, tok, nil)
		if st != http.StatusOK {
			t.Fatalf("get device after preferred_codec=%q status = %d body=%s", wantCodec, st, getBody)
		}
		var got deviceJSON
		if err := json.Unmarshal(getBody, &got); err != nil {
			t.Fatal(err)
		}
		if got.PreferredCodec != wantCodec {
			t.Fatalf("GET device after PATCH preferred_codec=%q returned %q, want %q", wantCodec, got.PreferredCodec, wantCodec)
		}
	}

	// PATCH device metadata & verify auth_policy=pin rejects SessionModeTrusted
	grp := "深圳机房"
	fav := true
	pol := "pin"
	mac := "AA:BB:CC:DD:EE:FF"
	cands := []store.MACCandidate{
		{MAC: "70-85-c2-aa-bb-cc", Interface: "en0", IPv4: "192.168.1.10", Wired: true, Primary: true},
		{MAC: "ac:de:48:11:22:33", Interface: "en1", IPv4: "192.168.1.20"},
	}
	ip := "10.0.0.12"
	status, patchBody := env.request(http.MethodPatch, "/api/v1/devices/"+tgt.ID, tok, updateDeviceRequest{
		GroupName: &grp, Favorite: &fav, AuthPolicy: &pol, MACAddress: &mac, MACCandidates: &cands, LastIP: &ip,
	})
	if status != http.StatusOK {
		t.Fatalf("patch device status = %d body=%s", status, patchBody)
	}
	var patched deviceJSON
	if err := json.Unmarshal(patchBody, &patched); err != nil {
		t.Fatal(err)
	}
	if patched.GroupName != grp || !patched.Favorite || patched.AuthPolicy != "pin" || patched.MACAddress != mac || patched.LastIP != ip || len(patched.MACCandidates) != 2 || patched.MACCandidates[0].MAC != "70:85:C2:AA:BB:CC" {
		t.Fatalf("patched device = %+v", patched)
	}
	sanitized := sanitizeGuestTarget(store.Device{MACAddress: mac, MACCandidates: patched.MACCandidates})
	if sanitized.MACAddress != "" || len(sanitized.MACCandidates) != 0 {
		t.Fatalf("sanitizeGuestTarget leaked MAC info: %+v", sanitized)
	}

	// Online target with auth_policy=pin must reject trusted session request
	connTarget, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
		Subprotocols: []string{"deskpeer.v1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer connTarget.Close(websocket.StatusNormalClosure, "")
	writeEnvelope(t, connTarget, protocol.TypeClientHello, "", tgt.ID, "", protocol.ClientHelloPayload{
		Platform: "windows", DeviceName: "Office-PC",
	})
	// Wait until target hello registers in hub
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := env.server.hub.get(tgt.ID); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	writeEnvelope(t, connMobile, protocol.TypeSessionRequest, "sess-pin-block", ctrl.ID, tgt.ID, protocol.SessionRequestPayload{
		Mode: protocol.SessionModeTrusted,
	})
	gotRejectErr := false
	for !gotRejectErr {
		mt, data, err := connMobile.Read(ctx)
		if err != nil {
			t.Fatalf("read error frame: %v", err)
		}
		if mt != websocket.MessageText {
			continue
		}
		var msg protocol.Envelope
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type == protocol.TypeError {
			gotRejectErr = true
		}
	}

	// QR mobile approval flow with challenge verification
	qrStarted, err := api.StartQRAuth(ctx)
	if err != nil || qrStarted.QRID == "" || qrStarted.Challenge == "" {
		t.Fatalf("StartQRAuth failed: %+v err=%v", qrStarted, err)
	}
	// Wrong challenge must fail with 403
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/qr/"+qrStarted.QRID+"/poll", "", qrPollRequest{Challenge: "wrong-challenge"}); st != http.StatusForbidden {
		t.Fatalf("qr poll wrong challenge status = %d, want 403", st)
	}
	// Approving invalid ID returns 410 and must not leak DB tokens
	beforeTokCount := countAuthTokenRows(t, env.server.cfg.DatabasePath)
	if st, _ := env.request(http.MethodPost, "/api/v1/auth/qr/nonexistent-qr/approve", tok, map[string]string{}); st != http.StatusGone {
		t.Fatalf("qr approve nonexistent status = %d, want 410", st)
	}
	if afterTokCount := countAuthTokenRows(t, env.server.cfg.DatabasePath); afterTokCount != beforeTokCount {
		t.Fatalf("auth_tokens leaked on failed qr approve: before=%d after=%d", beforeTokCount, afterTokCount)
	}

	if st, body := env.request(http.MethodPost, "/api/v1/auth/qr/"+qrStarted.QRID+"/approve", tok, map[string]string{}); st != http.StatusOK {
		t.Fatalf("qr approve status = %d body=%s", st, body)
	}
	pollResp, err := api.PollQRAuth(ctx, qrStarted.QRID, qrStarted.Challenge)
	if err != nil || pollResp.Status != "approved" || pollResp.AccessToken == "" {
		t.Fatalf("PollQRAuth = %+v err=%v", pollResp, err)
	}
}

func countAuthTokenRows(t *testing.T, dbPath string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM auth_tokens`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFixedDeviceCodeJoinAndUnattendedRouting(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// Create User A target with sensitive metadata that must be sanitized for guests.
	target, err := env.store.CreateDevice(ctx, env.user.ID, "UserA-PC", "windows", "pub-target-a", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(target.DeviceCode) != 9 {
		t.Fatalf("target.DeviceCode = %q, want 9 digits", target.DeviceCode)
	}
	grp := "SecretGroup"
	fav := true
	mac := "aa:bb:cc:dd:ee:ff"
	ip := "10.20.30.40"
	tags := "private,prod"
	if _, err := env.store.UpdateDeviceMetadata(ctx, env.user.ID, target.ID, store.DevicePatch{
		GroupName:  &grp,
		Favorite:   &fav,
		MACAddress: &mac,
		LastIP:     &ip,
		Tags:       &tags,
	}); err != nil {
		t.Fatal(err)
	}

	accessA, _, err := env.store.CreateAuthToken(ctx, env.user.ID, store.TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	targetConn := dialWS(t, env.http.URL, accessA)
	defer targetConn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, targetConn, protocol.TypeClientHello, "", target.ID, "", protocol.ClientHelloPayload{
		Platform: "windows", DeviceName: "UserA-PC",
	})
	readUntilType(t, targetConn, protocol.TypePresenceUpdate, 5*time.Second)

	// User B exists as a separate account whose device list must remain untouched.
	userBHash, err := auth.HashPassword("user-b-password-123")
	if err != nil {
		t.Fatal(err)
	}
	userB, err := env.store.CreateUser(ctx, "userb@example.com", userBHash, "user")
	if err != nil {
		t.Fatal(err)
	}
	accessB, _, err := env.store.CreateAuthToken(ctx, userB.ID, store.TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	// Join via User A's fixed 9-digit device_code.
	status, body := env.request(http.MethodPost, "/api/v1/guest/join", "", map[string]string{"code": target.DeviceCode})
	if status != http.StatusOK {
		t.Fatalf("fixed code join status = %d body=%s", status, body)
	}
	var joined struct {
		DeviceID        string     `json:"device_id"`
		Token           string     `json:"token"`
		AllowUnattended bool       `json:"allow_unattended"`
		Target          deviceJSON `json:"target"`
	}
	if err := json.Unmarshal(body, &joined); err != nil {
		t.Fatal(err)
	}
	if !joined.AllowUnattended {
		t.Fatalf("expected allow_unattended=true, body=%s", body)
	}
	if !joined.Target.Online || joined.Target.ID != target.ID {
		t.Fatalf("unexpected joined target: %+v", joined.Target)
	}
	if joined.Target.LastIP != "" || joined.Target.MACAddress != "" || joined.Target.GroupName != "" || joined.Target.Tags != "" || joined.Target.Favorite || joined.Target.DeviceCode != "" {
		t.Fatalf("private metadata leaked in guest join response: %+v", joined.Target)
	}

	guestConn := dialGuestWS(t, env.http.URL, joined.Token)
	defer guestConn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, guestConn, protocol.TypeClientHello, "", joined.DeviceID, "", protocol.ClientHelloPayload{
		Platform: "android", DeviceName: "UserB-Phone",
	})

	// Trusted mode is always forbidden on /ws/guest.
	trustedID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, trustedID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode: protocol.SessionModeTrusted,
	})
	errEnv := readUntilType(t, guestConn, protocol.TypeError, 5*time.Second)
	if errEnv.SessionID != trustedID {
		t.Fatalf("expected error for trusted session, got %#v", errEnv)
	}

	// Unattended without encrypted PIN payload is rejected.
	emptyPinID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, emptyPinID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode: protocol.SessionModeUnattended,
	})
	errEnv = readUntilType(t, guestConn, protocol.TypeError, 5*time.Second)
	if errEnv.SessionID != emptyPinID {
		t.Fatalf("expected error for empty unattended PIN, got %#v", errEnv)
	}

	// Unattended with encrypted PIN payload forwards to User A's target.
	unattendedID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, unattendedID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: "encrypted-pin-blob",
	})
	forwarded := readUntilType(t, targetConn, protocol.TypeSessionRequest, 5*time.Second)
	if forwarded.SessionID != unattendedID || forwarded.DeviceID != joined.DeviceID || forwarded.TargetDeviceID != target.ID {
		t.Fatalf("bad forwarded fixed-code unattended request: %#v", forwarded)
	}
	var forwardedPayload protocol.SessionRequestPayload
	if err := forwarded.DecodePayload(&forwardedPayload); err != nil {
		t.Fatal(err)
	}
	if forwardedPayload.Mode != protocol.SessionModeUnattended || forwardedPayload.Unattended != "encrypted-pin-blob" {
		t.Fatalf("bad forwarded payload: %+v", forwardedPayload)
	}

	// Cross-account check: User A and User B device lists remain isolated.
	stB, bodyB := env.request(http.MethodGet, "/api/v1/devices", accessB, nil)
	if stB != http.StatusOK {
		t.Fatalf("user B list devices status=%d body=%s", stB, bodyB)
	}
	var listB struct {
		Devices []deviceJSON `json:"devices"`
	}
	if err := json.Unmarshal(bodyB, &listB); err != nil {
		t.Fatal(err)
	}
	if len(listB.Devices) != 0 {
		t.Fatalf("user B device list should remain empty, got %+v", listB.Devices)
	}

	// AuthPolicy "attended" blocks external unattended requests.
	attendedPolicy := "attended"
	if _, err := env.store.UpdateDeviceMetadata(ctx, env.user.ID, target.ID, store.DevicePatch{
		AuthPolicy: &attendedPolicy,
	}); err != nil {
		t.Fatal(err)
	}
	blockedID := protocol.NewID()
	writeEnvelope(t, guestConn, protocol.TypeSessionRequest, blockedID, joined.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: "encrypted-pin-blob",
	})
	errEnv = readUntilType(t, guestConn, protocol.TypeError, 5*time.Second)
	if errEnv.SessionID != blockedID {
		t.Fatalf("expected error when auth_policy=attended, got %#v", errEnv)
	}
}

func TestExternalUnattendedWSRateLimiting(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	target, err := env.store.CreateDevice(ctx, env.user.ID, "RateTarget", "windows", "pub-rate", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	access, _, err := env.store.CreateAuthToken(ctx, env.user.ID, store.TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	targetConn := dialWS(t, env.http.URL, access)
	defer targetConn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, targetConn, protocol.TypeClientHello, "", target.ID, "", protocol.ClientHelloPayload{
		Platform: "windows", DeviceName: "RateTarget",
	})
	readUntilType(t, targetConn, protocol.TypePresenceUpdate, 5*time.Second)

	// 1) IP limiter: 10 attempts allowed from same IP, 11th rejected.
	joinedIP, err := env.server.guests.joinFixedTarget(target, "203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	guestIPConn := dialGuestWS(t, env.http.URL, joinedIP.Token)
	defer guestIPConn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, guestIPConn, protocol.TypeClientHello, "", joinedIP.DeviceID, "", protocol.ClientHelloPayload{
		Platform: "android", DeviceName: "Attacker-1",
	})

	for i := 0; i < unattendedIPAttemptLimit; i++ {
		sid := protocol.NewID()
		writeEnvelope(t, guestIPConn, protocol.TypeSessionRequest, sid, joinedIP.DeviceID, target.ID, protocol.SessionRequestPayload{
			Mode:       protocol.SessionModeUnattended,
			Unattended: "enc",
		})
		msg := readUntilType(t, targetConn, protocol.TypeSessionRequest, 5*time.Second)
		if msg.SessionID != sid {
			t.Fatalf("attempt %d mismatch: %s != %s", i, msg.SessionID, sid)
		}
	}
	blockedIPSession := protocol.NewID()
	writeEnvelope(t, guestIPConn, protocol.TypeSessionRequest, blockedIPSession, joinedIP.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: "enc",
	})
	errEnv := readUntilType(t, guestIPConn, protocol.TypeError, 5*time.Second)
	if errEnv.SessionID != blockedIPSession {
		t.Fatalf("expected IP rate-limit error, got %#v", errEnv)
	}

	// 2) Target limiter: 10 attempts already used on target; 5 more from a new IP succeed, 16th overall is rejected.
	joinedIP2, err := env.server.guests.joinFixedTarget(target, "203.0.113.11")
	if err != nil {
		t.Fatal(err)
	}
	guestIP2Conn := dialGuestWS(t, env.http.URL, joinedIP2.Token)
	defer guestIP2Conn.Close(websocket.StatusNormalClosure, "bye")
	writeEnvelope(t, guestIP2Conn, protocol.TypeClientHello, "", joinedIP2.DeviceID, "", protocol.ClientHelloPayload{
		Platform: "android", DeviceName: "Attacker-2",
	})

	remainingTarget := unattendedTargetAttemptLimit - unattendedIPAttemptLimit
	for i := 0; i < remainingTarget; i++ {
		sid := protocol.NewID()
		writeEnvelope(t, guestIP2Conn, protocol.TypeSessionRequest, sid, joinedIP2.DeviceID, target.ID, protocol.SessionRequestPayload{
			Mode:       protocol.SessionModeUnattended,
			Unattended: "enc",
		})
		msg := readUntilType(t, targetConn, protocol.TypeSessionRequest, 5*time.Second)
		if msg.SessionID != sid {
			t.Fatalf("remaining attempt %d mismatch: %s != %s", i, msg.SessionID, sid)
		}
	}
	blockedTargetSession := protocol.NewID()
	writeEnvelope(t, guestIP2Conn, protocol.TypeSessionRequest, blockedTargetSession, joinedIP2.DeviceID, target.ID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: "enc",
	})
	errEnv = readUntilType(t, guestIP2Conn, protocol.TypeError, 5*time.Second)
	if errEnv.SessionID != blockedTargetSession {
		t.Fatalf("expected target rate-limit error, got %#v", errEnv)
	}
}

func TestPrepareAndValidateSessionRequestPreservesUnknownFieldsAndStripsSpoofedCaseVariants(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ctrlDev, err := env.store.CreateDevice(ctx, env.user.ID, "Trusted-Mac", "darwin", "ed25519-real-pubkey", store.DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	targetDev, err := env.store.CreateDevice(ctx, env.user.ID, "Workstation", "windows", "ed25519-target-pubkey", store.DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}

	controller := &client{deviceID: ctrlDev.ID, user: env.user}
	target := &client{deviceID: targetDev.ID, user: env.user}

	// Include session_kind, a future unknown extension object, and mixed-case spoofed controller metadata.
	reqEnv := protocol.Envelope{
		V:              protocol.Version,
		ID:             protocol.NewID(),
		Type:           protocol.TypeSessionRequest,
		TS:             time.Now().Unix(),
		SessionID:      protocol.NewID(),
		DeviceID:       ctrlDev.ID,
		TargetDeviceID: targetDev.ID,
		Payload: json.RawMessage(`{
			"mode":"trusted",
			"session_kind":"agent",
			"future_flag":{"v":2,"mode":"experimental"},
			"Controller_Email":"spoof@attacker.example",
			"CONTROLLER_PUBLIC_KEY":"spoof-key"
		}`),
	}
	if err := env.server.prepareAndValidateSessionRequest(ctx, controller, target, &reqEnv); err != nil {
		t.Fatalf("prepareAndValidateSessionRequest(account) failed: %v", err)
	}

	var gotMap map[string]json.RawMessage
	if err := json.Unmarshal(reqEnv.Payload, &gotMap); err != nil {
		t.Fatalf("unmarshal patched payload: %v", err)
	}
	if string(gotMap["session_kind"]) != `"agent"` {
		t.Fatalf("session_kind = %s, want \"agent\"", gotMap["session_kind"])
	}
	if string(gotMap["future_flag"]) != `{"v":2,"mode":"experimental"}` {
		t.Fatalf("unknown field future_flag was stripped or mutated: %s", gotMap["future_flag"])
	}
	for k := range gotMap {
		if k != "controller_email" && strings.EqualFold(k, "controller_email") {
			t.Fatalf("mixed-case spoofed key %q survived", k)
		}
		if k != "controller_public_key" && strings.EqualFold(k, "controller_public_key") {
			t.Fatalf("mixed-case spoofed key %q survived", k)
		}
	}
	var decoded protocol.SessionRequestPayload
	if err := reqEnv.DecodePayload(&decoded); err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}
	if decoded.SessionKind != protocol.SessionKindAgent ||
		decoded.ControllerEmail != env.user.Email ||
		decoded.ControllerName != ctrlDev.Name ||
		decoded.ControllerOS != ctrlDev.Platform ||
		decoded.ControllerPublicKey != ctrlDev.PublicKey {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}

	// Guest path: must strip mixed-case controller_email/controller_public_key while preserving unknown fields.
	guestClient := &client{deviceID: "guest-1", guest: &guestMember{}}
	guestEnv := protocol.Envelope{
		V:              protocol.Version,
		ID:             protocol.NewID(),
		Type:           protocol.TypeSessionRequest,
		TS:             time.Now().Unix(),
		SessionID:      protocol.NewID(),
		DeviceID:       "guest-1",
		TargetDeviceID: targetDev.ID,
		Payload: json.RawMessage(`{
			"mode":"attended",
			"session_kind":"agent",
			"future_guest_ext":true,
			"Controller_Email":"spoof@attacker.example",
			"Controller_Public_Key":"spoof-guest-key"
		}`),
	}
	if err := env.server.prepareAndValidateSessionRequest(ctx, guestClient, target, &guestEnv); err != nil {
		t.Fatalf("prepareAndValidateSessionRequest(guest) failed: %v", err)
	}
	var guestDecoded protocol.SessionRequestPayload
	if err := guestEnv.DecodePayload(&guestDecoded); err != nil {
		t.Fatalf("DecodePayload(guest): %v", err)
	}
	if guestDecoded.ControllerEmail != "" || guestDecoded.ControllerPublicKey != "" {
		t.Fatalf("guest spoofed fields leaked: %+v", guestDecoded)
	}
	var guestMap map[string]json.RawMessage
	if err := json.Unmarshal(guestEnv.Payload, &guestMap); err != nil {
		t.Fatalf("unmarshal guest payload: %v", err)
	}
	if string(guestMap["session_kind"]) != `"agent"` || string(guestMap["future_guest_ext"]) != `true` {
		t.Fatalf("guest payload dropped fields: %s", guestEnv.Payload)
	}
}

func TestCreateControllerDeviceDeduplicatesReLoginAndReinstall(t *testing.T) {
	env := newTestEnv(t)
	tok, _, err := env.store.CreateAuthToken(context.Background(), env.user.ID, store.TokenAccess, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status1, body1 := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "OPPO PME110 (controller)", Platform: "android", PublicKey: "pk-v1", Role: store.DeviceRoleController,
	})
	if status1 != http.StatusCreated {
		t.Fatalf("first create = %d %s", status1, body1)
	}
	var d1 deviceJSON
	if err := json.Unmarshal(body1, &d1); err != nil {
		t.Fatal(err)
	}

	// Same key re-login reuses the exact same device ID.
	status2, body2 := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "OPPO PME110", Platform: "android", PublicKey: "pk-v1", Role: store.DeviceRoleController,
	})
	if status2 != http.StatusCreated {
		t.Fatalf("second create = %d %s", status2, body2)
	}
	var d2 deviceJSON
	if err := json.Unmarshal(body2, &d2); err != nil {
		t.Fatal(err)
	}
	if d2.ID != d1.ID {
		t.Fatalf("expected re-login to reuse %s, got %s", d1.ID, d2.ID)
	}

	// Reinstall (new key, same mobile platform+name) also reuses and refreshes public key.
	status3, body3 := env.request(http.MethodPost, "/api/v1/devices", tok, createDeviceRequest{
		Name: "OPPO PME110", Platform: "android", PublicKey: "pk-v2", Role: store.DeviceRoleController,
	})
	if status3 != http.StatusCreated {
		t.Fatalf("third create = %d %s", status3, body3)
	}
	var d3 deviceJSON
	if err := json.Unmarshal(body3, &d3); err != nil {
		t.Fatal(err)
	}
	if d3.ID != d1.ID || d3.PublicKey != "pk-v2" {
		t.Fatalf("expected reinstall to reuse %s with pk-v2, got %+v", d1.ID, d3)
	}

	devices, err := env.store.ListDevices(context.Background(), env.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 {
		t.Fatalf("expected 1 deduplicated mobile controller in store, got %d", len(devices))
	}
}

func TestIssueAgentSessionDecouplesDesktopAndServiceRefreshChains(t *testing.T) {
	env := newTestEnv(t)

	// Unauthenticated request must be rejected.
	if status, _ := env.request(http.MethodPost, "/api/v1/auth/agent-session", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated agent-session status = %d, want 401", status)
	}

	// Desktop logs in and gets D1.
	status, body := env.request(http.MethodPost, "/api/v1/auth/login", "", loginRequest{
		Email: "test@example.com", Password: "correct-horse-battery-staple",
	})
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, body)
	}
	var desktop1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &desktop1); err != nil {
		t.Fatal(err)
	}

	// Desktop issues an independent agent session S1 (empty body also accepted).
	status, body = env.request(http.MethodPost, "/api/v1/auth/agent-session", desktop1.AccessToken, nil)
	if status != http.StatusOK {
		t.Fatalf("agent-session status = %d body=%s", status, body)
	}
	var agent1 struct {
		AccessToken     string    `json:"access_token"`
		RefreshToken    string    `json:"refresh_token"`
		TokenType       string    `json:"token_type"`
		ExpiresIn       int64     `json:"expires_in"`
		AccessExpiresAt time.Time `json:"access_expires_at"`
		User            struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &agent1); err != nil {
		t.Fatal(err)
	}
	if agent1.AccessToken == "" || agent1.RefreshToken == "" || agent1.AccessExpiresAt.IsZero() || agent1.ExpiresIn <= 0 {
		t.Fatalf("incomplete agent-session response: %+v", agent1)
	}
	if agent1.AccessToken == desktop1.AccessToken || agent1.RefreshToken == desktop1.RefreshToken {
		t.Fatal("agent-session reused desktop tokens instead of issuing independent tokens")
	}
	if agent1.User.ID != env.user.ID {
		t.Fatalf("user.id = %q, want %q", agent1.User.ID, env.user.ID)
	}

	// Desktop's existing access token and refresh token remain valid.
	if status, _ := env.request(http.MethodGet, "/api/v1/me", desktop1.AccessToken, nil); status != http.StatusOK {
		t.Fatalf("desktop access token invalidated after agent-session: status=%d", status)
	}
	if status, _ := env.request(http.MethodGet, "/api/v1/me", agent1.AccessToken, nil); status != http.StatusOK {
		t.Fatalf("agent access token invalid: status=%d", status)
	}

	// Desktop rotates D1 -> D2; agent's S1 refresh token MUST still succeed!
	status, body = env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: desktop1.RefreshToken})
	if status != http.StatusOK {
		t.Fatalf("desktop refresh status = %d body=%s", status, body)
	}
	var desktop2 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &desktop2); err != nil {
		t.Fatal(err)
	}

	status, body = env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: agent1.RefreshToken})
	if status != http.StatusOK {
		t.Fatalf("agent refresh after desktop rotation failed: status=%d body=%s", status, body)
	}
	var agent2 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &agent2); err != nil {
		t.Fatal(err)
	}

	// Agent rotates S2 -> S3; desktop's D2 refresh token MUST still succeed!
	status, _ = env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: agent2.RefreshToken})
	if status != http.StatusOK {
		t.Fatalf("agent second refresh failed: status=%d", status)
	}
	status, _ = env.request(http.MethodPost, "/api/v1/auth/refresh", "", refreshRequest{RefreshToken: desktop2.RefreshToken})
	if status != http.StatusOK {
		t.Fatalf("desktop refresh after agent rotation failed: status=%d", status)
	}

	// Revoking one session chain does not revoke the other.
	status, _ = env.request(http.MethodPost, "/api/v1/auth/logout", agent2.AccessToken, refreshRequest{RefreshToken: agent2.RefreshToken})
	if status != http.StatusNoContent {
		t.Fatalf("agent logout status = %d, want 204", status)
	}
	if status, _ := env.request(http.MethodGet, "/api/v1/me", desktop2.AccessToken, nil); status != http.StatusOK {
		t.Fatalf("desktop access revoked when agent session logged out: status=%d", status)
	}

	// Concurrent agent-session issuance under -race must succeed without conflict.
	var wg sync.WaitGroup
	errs := make(chan int, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, _ := env.request(http.MethodPost, "/api/v1/auth/agent-session", desktop2.AccessToken, map[string]string{})
			if st != http.StatusOK {
				errs <- st
			}
		}()
	}
	wg.Wait()
	close(errs)
	for st := range errs {
		t.Fatalf("concurrent agent-session status = %d", st)
	}
}
