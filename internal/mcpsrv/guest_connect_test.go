package mcpsrv

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
)

func newTestAuthManagerForURL(t *testing.T, serverURL string, withAuth bool) *AuthManager {
	t.Helper()
	dir := t.TempDir()
	am := &AuthManager{
		client:          client.New(serverURL),
		sessionPath:     filepath.Join(dir, "mcp-session.json"),
		desktopSessPath: filepath.Join(dir, "desktop-session.json"),
		identityPath:    filepath.Join(dir, "mcp-identity.json"),
		deviceStatePath: filepath.Join(dir, "mcp-device.json"),
		agentConfigPath: filepath.Join(dir, "agent.json"),
	}
	if withAuth {
		am.client.SetSession("acct-access-token", "acct-refresh-token", time.Now().Add(time.Hour))
		am.user = client.User{ID: "user-1", Email: "tester@example.com"}
	}
	return am
}

func newTestLiveBackendWithAuth(t *testing.T, am *AuthManager, allowDevices []string, allowSelf bool) *LiveBackend {
	t.Helper()
	allow := make(map[string]bool)
	for _, item := range allowDevices {
		item = strings.TrimSpace(item)
		if item != "" {
			allow[strings.ToLower(item)] = true
			if norm := strings.ToLower(normalizeDeviceCodeKey(item)); norm != "" {
				allow[norm] = true
			}
		}
	}
	be := &LiveBackend{
		auth: am,
		cfg: ServerConfig{
			AllowDevices: allowDevices,
			AllowSelf:    allowSelf,
			Version:      "0.1.63-test",
			Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
		idleTimeout:  time.Hour,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		allowDevices: allow,
		sessions:     make(map[string]*mcpSession),
		stopCh:       make(chan struct{}),
	}
	t.Cleanup(be.Close)
	return be
}

func TestNormalizeRemoteCodeDigits(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"502296441", "502296441"},
		{"502 296 441", "502296441"},
		{"502-296-441", "502296441"},
		{" 502-296 441 ", "502296441"},
		{"12345678", ""},
		{"1234567890", ""},
		{"16d3eff12d1fac6ae63dff00d6160567", ""},
		{"50229644a", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := normalizeRemoteCodeDigits(tc.in); got != tc.want {
			t.Errorf("normalizeRemoteCodeDigits(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveConnectTargetGuestFallbackPermanentCode(t *testing.T) {
	var joinCalls atomic.Int32
	var receivedCode string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []client.Device{
				{ID: "owned-1", Name: "My-PC", Platform: "windows", Online: true, Role: "target", DeviceCode: "421100887"},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/guest/join":
			joinCalls.Add(1)
			var body struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			receivedCode = body.Code
			_ = json.NewEncoder(w).Encode(client.GuestJoin{
				DeviceID:        "guest-ephemeral-1",
				Token:           "guest-bearer-token",
				ExpiresAt:       time.Now().Add(time.Hour).Unix(),
				AllowUnattended: true,
				Target: client.Device{
					ID:        "friend-dev-1",
					Name:      "Friend-PC",
					Platform:  "windows",
					Online:    true,
					PublicKey: "friend-pub-key",
					// Intentionally empty, matching sanitizeGuestTarget on the real server.
					DeviceCode: "",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	am := newTestAuthManagerForURL(t, ts.URL, true)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	target, err := be.resolveConnectTarget(context.Background(), ConnectRequest{
		DeviceID: "502 296-441",
	})
	if err != nil {
		t.Fatalf("resolveConnectTarget failed: %v", err)
	}
	if joinCalls.Load() != 1 || receivedCode != "502296441" {
		t.Fatalf("expected 1 guest/join call with 502296441, got calls=%d code=%q", joinCalls.Load(), receivedCode)
	}
	if !target.guestMode || !target.allowUnattended {
		t.Fatalf("expected guestMode=true allowUnattended=true, got %+v", target)
	}
	if target.localID != "guest-ephemeral-1" || target.device.ID != "friend-dev-1" {
		t.Fatalf("unexpected target ids: localID=%q targetID=%q", target.localID, target.device.ID)
	}
	if target.dialCode != "502296441" || target.device.DeviceCode != "502296441" {
		t.Fatalf("expected preserved permanent code 502296441, got dialCode=%q deviceCode=%q", target.dialCode, target.device.DeviceCode)
	}
	if target.signalClient == am.Client() || !target.signalClient.GuestSignal() {
		t.Fatalf("expected isolated guest signal client, got same=%v guest=%v", target.signalClient == am.Client(), target.signalClient.GuestSignal())
	}
	if am.Client().AccessToken() != "acct-access-token" || am.Client().GuestSignal() {
		t.Fatalf("account client was mutated by guest join: token=%q guest=%v", am.Client().AccessToken(), am.Client().GuestSignal())
	}
}

func TestResolveConnectTargetPrefersAccountDeviceBeforeGuestJoin(t *testing.T) {
	var joinCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []client.Device{
				{ID: "owned-1", Name: "My-PC", Platform: "windows", Online: true, Role: "target", DeviceCode: "421100887"},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(client.Device{ID: "ctrl-1", Name: "DeskPeer MCP", Role: "controller"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/guest/join":
			joinCalls.Add(1)
			http.Error(w, "unexpected guest join", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	am := newTestAuthManagerForURL(t, ts.URL, true)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	target, err := be.resolveConnectTarget(context.Background(), ConnectRequest{
		DeviceID: "421 100 887",
	})
	if err != nil {
		t.Fatalf("resolveConnectTarget failed: %v", err)
	}
	if joinCalls.Load() != 0 {
		t.Fatalf("expected 0 guest/join calls for owned device code, got %d", joinCalls.Load())
	}
	if target.guestMode || target.device.ID != "owned-1" || target.signalClient != am.Client() {
		t.Fatalf("expected authenticated owned target, got %+v", target)
	}
}

func TestResolveConnectTargetGuestWorksWithoutAccountLogin(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/guest/join" {
			_ = json.NewEncoder(w).Encode(client.GuestJoin{
				DeviceID:        "guest-anon-1",
				Token:           "guest-token-anon",
				ExpiresAt:       time.Now().Add(time.Hour).Unix(),
				AllowUnattended: true,
				Target:          client.Device{ID: "friend-dev-2", Name: "Friend-Mac", Platform: "darwin", Online: true},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	// Unauthenticated AuthManager with isolated empty temp paths.
	t.Setenv("DESKPEER_MCP_ACCESS_TOKEN", "")
	t.Setenv("DESKPEER_MCP_REFRESH_TOKEN", "")
	t.Setenv("DESKPEER_MCP_EMAIL", "")
	t.Setenv("DESKPEER_MCP_PASSWORD", "")

	am := newTestAuthManagerForURL(t, ts.URL, false)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	target, err := be.resolveConnectTarget(context.Background(), ConnectRequest{DeviceID: "502296441"})
	if err != nil {
		t.Fatalf("expected unauthenticated 9-digit guest join to succeed, got: %v", err)
	}
	if !target.guestMode || target.localID != "guest-anon-1" || target.identity == nil {
		t.Fatalf("unexpected guest target: %+v", target)
	}

	// Non-9-digit device lookup without auth must still fail with auth error.
	if _, err := be.resolveConnectTarget(context.Background(), ConnectRequest{DeviceName: "My-PC"}); err == nil || !strings.Contains(err.Error(), "not authenticated") {
		t.Fatalf("expected auth error for device_name without login, got: %v", err)
	}
}

func TestResolveConnectTargetRejectsPINOnTemporaryGuestCode(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []client.Device{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/guest/join":
			_ = json.NewEncoder(w).Encode(client.GuestJoin{
				DeviceID:        "guest-temp-1",
				Token:           "guest-temp-tok",
				ExpiresAt:       time.Now().Add(time.Hour).Unix(),
				AllowUnattended: false,
				Target:          client.Device{ID: "temp-dev-1", Name: "Temp-Host", Platform: "windows", Online: true},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	am := newTestAuthManagerForURL(t, ts.URL, true)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	_, err := be.resolveConnectTarget(context.Background(), ConnectRequest{
		DeviceID: "999888777",
		PIN:      "123456",
	})
	if err == nil || !strings.Contains(err.Error(), "temporary guest code") {
		t.Fatalf("expected temporary guest code PIN rejection, got: %v", err)
	}
}

func TestConnectGuestPoliciesAndSignalingHandshake(t *testing.T) {
	targetID, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate target identity: %v", err)
	}
	targetPub, err := targetID.PublicBundle()
	if err != nil {
		t.Fatalf("target public bundle: %v", err)
	}

	var targetOnline atomic.Bool
	targetOnline.Store(true)
	var lastHello atomic.Pointer[protocol.Envelope]
	var lastSessionReq atomic.Pointer[protocol.Envelope]
	var guestJoinCalls atomic.Int32
	var guestICECalls atomic.Int32

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []client.Device{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/guest/join":
			guestJoinCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(client.GuestJoin{
				DeviceID:        "guest-ctrl-42",
				Token:           "guest-tok-42",
				ExpiresAt:       time.Now().Add(time.Hour).Unix(),
				AllowUnattended: true,
				Target: client.Device{
					ID:        "friend-target-42",
					Name:      "Friend-PC",
					Platform:  "windows",
					Online:    targetOnline.Load(),
					PublicKey: targetPub,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/guest/ice":
			if r.Header.Get("Authorization") != "Bearer guest-tok-42" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			guestICECalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(client.ICECredentials{
				URLs:      []string{},
				ExpiresAt: time.Now().Add(time.Hour).Unix(),
			})
		case r.URL.Path == "/ws/guest":
			if r.Header.Get("Authorization") != "Bearer guest-tok-42" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			conn, wsErr := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"deskpeer.v1"}})
			if wsErr != nil {
				return
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			for i := 0; i < 2; i++ {
				_, data, rErr := conn.Read(ctx)
				if rErr != nil {
					return
				}
				var env protocol.Envelope
				if err := json.Unmarshal(data, &env); err != nil {
					return
				}
				switch env.Type {
				case protocol.TypeClientHello:
					eCopy := env
					lastHello.Store(&eCopy)
				case protocol.TypeSessionRequest:
					eCopy := env
					lastSessionReq.Store(&eCopy)
					rej, _ := protocol.NewEnvelope(protocol.TypeSessionReject, env.SessionID, "friend-target-42", env.DeviceID, protocol.SessionAcceptPayload{
						Accepted: false,
						Reason:   "test handshake inspected",
					})
					raw, _ := json.Marshal(rej)
					_ = conn.Write(ctx, websocket.MessageText, raw)
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	// 1. --allow-devices blocks non-allowlisted guest code BEFORE /api/v1/guest/join,
	// without disclosing remote target name/ID, and never trusts remote dev.Name in guest mode.
	amBlocked := newTestAuthManagerForURL(t, ts.URL, true)
	beBlocked := newTestLiveBackendWithAuth(t, amBlocked, []string{"111222333", "Friend-PC"}, false)
	err = func() error {
		_, cErr := beBlocked.Connect(context.Background(), ConnectRequest{DeviceID: "502296441", ForceRelay: true})
		return cErr
	}()
	if err == nil || !strings.Contains(err.Error(), "--allow-devices") {
		t.Fatalf("expected --allow-devices block, got: %v", err)
	}
	if strings.Contains(err.Error(), "Friend-PC") || strings.Contains(err.Error(), "friend-target-42") {
		t.Fatalf("blocked guest error must not disclose remote target name/ID: %v", err)
	}
	if guestJoinCalls.Load() != 0 {
		t.Fatalf("expected --allow-devices to block before calling /api/v1/guest/join, got %d calls", guestJoinCalls.Load())
	}
	if beBlocked.deviceAllowedWithCode(client.Device{ID: "friend-target-42", Name: "Friend-PC"}, "502296441", true) {
		t.Fatal("guest mode allowlist must never match remote self-reported dev.Name")
	}
	if !beBlocked.deviceAllowedWithCode(client.Device{ID: "friend-target-42", Name: "Friend-PC"}, "502296441", false) {
		t.Fatal("account device allowlist must still match owned/granted dev.Name")
	}
	if _, nilAuthErr := (&LiveBackend{}).resolveConnectTarget(context.Background(), ConnectRequest{DeviceID: "502296441"}); nilAuthErr == nil {
		t.Fatal("expected clean error instead of panic when AuthManager is nil")
	}

	// 2. --allow-self blocks dialing local host's own permanent code.
	amSelf := newTestAuthManagerForURL(t, ts.URL, true)
	_ = os.WriteFile(amSelf.agentConfigPath, []byte(`{"device_id":"friend-target-42"}`), 0o600)
	beSelf := newTestLiveBackendWithAuth(t, amSelf, nil, false)
	if _, err := beSelf.Connect(context.Background(), ConnectRequest{DeviceID: "502296441", ForceRelay: true}); err == nil || !strings.Contains(err.Error(), "--allow-self") {
		t.Fatalf("expected --allow-self block, got: %v", err)
	}

	// 3. Offline guest target returns clean offline error without WoL advice.
	targetOnline.Store(false)
	amOffline := newTestAuthManagerForURL(t, ts.URL, true)
	beOffline := newTestLiveBackendWithAuth(t, amOffline, nil, false)
	if _, err := beOffline.Connect(context.Background(), ConnectRequest{DeviceID: "502296441", ForceRelay: true}); err == nil || !strings.Contains(err.Error(), "is offline") || strings.Contains(err.Error(), "deskpeer_wake_device") {
		t.Fatalf("expected plain offline error for guest target, got: %v", err)
	}
	targetOnline.Store(true)

	// 4. Attended guest handshake (allowlisted with formatted spaces) sends mode="attended" and guest localID.
	amAtt := newTestAuthManagerForURL(t, ts.URL, true)
	beAtt := newTestLiveBackendWithAuth(t, amAtt, []string{"502 296 441"}, false)
	_, err = beAtt.Connect(context.Background(), ConnectRequest{
		DeviceID:   "502-296-441",
		ForceRelay: true,
		TimeoutSec: 10,
	})
	if err == nil || !strings.Contains(err.Error(), "test handshake inspected") {
		t.Fatalf("expected mock reject after handshake inspection, got: %v", err)
	}
	if guestICECalls.Load() < 1 {
		t.Fatal("expected /api/v1/guest/ice to be called")
	}
	helloEnv := lastHello.Load()
	reqEnv := lastSessionReq.Load()
	if helloEnv == nil || helloEnv.DeviceID != "guest-ctrl-42" {
		t.Fatalf("expected ClientHello from guest-ctrl-42, got %+v", helloEnv)
	}
	if reqEnv == nil || reqEnv.DeviceID != "guest-ctrl-42" || reqEnv.TargetDeviceID != "friend-target-42" {
		t.Fatalf("unexpected SessionRequest envelope: %+v", reqEnv)
	}
	var attPayload protocol.SessionRequestPayload
	if err := reqEnv.DecodePayload(&attPayload); err != nil {
		t.Fatalf("decode attended payload: %v", err)
	}
	if attPayload.Mode != protocol.SessionModeAttended {
		t.Fatalf("guest session without PIN MUST use mode=attended (never trusted), got %q", attPayload.Mode)
	}

	// 5. Unattended guest handshake with 6-digit PIN encrypts PIN bound to guest localID.
	lastSessionReq.Store(nil)
	_, err = beAtt.Connect(context.Background(), ConnectRequest{
		DeviceID:   "502296441",
		PIN:        "654321",
		ForceRelay: true,
		TimeoutSec: 10,
	})
	if err == nil || !strings.Contains(err.Error(), "test handshake inspected") {
		t.Fatalf("expected mock reject after unattended handshake inspection, got: %v", err)
	}
	unattEnv := lastSessionReq.Load()
	if unattEnv == nil {
		t.Fatal("expected unattended SessionRequest envelope")
	}
	var unattPayload protocol.SessionRequestPayload
	if err := unattEnv.DecodePayload(&unattPayload); err != nil {
		t.Fatalf("decode unattended payload: %v", err)
	}
	if unattPayload.Mode != protocol.SessionModeUnattended || unattPayload.Unattended == "" {
		t.Fatalf("expected mode=unattended with encrypted PIN, got mode=%q payloadLen=%d", unattPayload.Mode, len(unattPayload.Unattended))
	}
	plainPIN, err := securemsg.Decrypt(targetID, unattPayload.Unattended, securemsg.SessionContext(unattEnv.SessionID, "guest-ctrl-42", "friend-target-42"))
	if err != nil {
		t.Fatalf("target failed to decrypt unattended PIN: %v", err)
	}
	if string(plainPIN) != "654321" {
		t.Fatalf("decrypted PIN = %q, want 654321", string(plainPIN))
	}
}

func TestResolveOrReuseSessionMatchesOpenGuestDialCodeAndRequiresExplicitConnectWhenClosed(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/devices" {
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []client.Device{}})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	am := newTestAuthManagerForURL(t, ts.URL, true)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	// When no guest session is open, auto-connect must ask the caller to invoke deskpeer_connect first.
	if _, err := be.resolveOrReuseSession(context.Background(), "", "502296441", "", protocol.SessionKindDesktop, false); err == nil || !strings.Contains(err.Error(), "call deskpeer_connect first") {
		t.Fatalf("expected explicit deskpeer_connect guidance for unconnected cross-account code, got: %v", err)
	}

	// Once a guest session is open (even with sanitized empty DeviceCode), formatted 9-digit code reuses it!
	sess := newTestSession(t, "sess-guest-1", client.Device{ID: "friend-dev-1", Name: "Friend-PC"}, protocol.SessionKindDesktop, false)
	sess.dialCode = "502296441"
	sess.guestMode = true
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	got, err := be.resolveOrReuseSession(context.Background(), "", "502 296-441", "", protocol.SessionKindDesktop, false)
	if err != nil {
		t.Fatalf("expected open guest session reuse by formatted 9-digit device_id, got: %v", err)
	}
	if got.id != sess.id {
		t.Fatalf("reused session = %q, want %q", got.id, sess.id)
	}
	gotByName, err := be.resolveOrReuseSession(context.Background(), "", "", "502 296-441", protocol.SessionKindDesktop, false)
	if err != nil {
		t.Fatalf("expected open guest session reuse by formatted 9-digit device_name, got: %v", err)
	}
	if gotByName.id != sess.id {
		t.Fatalf("reused session via device_name = %q, want %q", gotByName.id, sess.id)
	}
}

func TestTerminalReadySyncsShellsAndAgentRunTimeoutReportsProgress(t *testing.T) {
	be := newTestLiveBackend(t, false)
	sess := newTestSession(t, "sess-diag-1", client.Device{ID: "dev-1", Name: "Win-Host"}, SessionKindOmni, false)

	// 1. TerminalMsgReady updates termShells even without an unsolicited initial TerminalMsgShells frame.
	readyRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:    protocol.TerminalMsgReady,
		ShellID: "cmd",
		Shell:   `C:\Windows\System32\cmd.exe`,
		Shells: []protocol.ShellProfile{
			{ID: "cmd", Name: "Command Prompt (cmd.exe)", IsDefault: true},
		},
	})
	sess.handleTerminalMessage(readyRaw)
	if !sess.isWindowsCmdShell("") {
		t.Fatal("expected TerminalMsgReady shells metadata to populate Windows cmd.exe detection")
	}

	// 2. AgentRun timeout deterministically reports status, thinking, partial_output, tools, and remote_session_id.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess.agentSendFn = func(raw string) error {
		var am protocol.AgentMessage
		_ = json.Unmarshal([]byte(raw), &am)
		if am.Type == protocol.AgentMsgRun {
			go func() {
				for _, ev := range []protocol.AgentMessage{
					{
						Type:           protocol.AgentMsgEvent,
						RunID:          am.RunID,
						ConversationID: "conv-timeout-1",
						Event:          &protocol.AgentStreamEvent{Kind: protocol.AgentEventStatus, Text: "Decoding file"},
					},
					{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: "Checking base64 layer"},
					},
					{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolName: "Read", Status: "running"},
					},
					{
						Type:  protocol.AgentMsgEvent,
						RunID: am.RunID,
						Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Partial decoded text"},
					},
				} {
					payload, _ := json.Marshal(ev)
					sess.handleAgentMessage(payload)
				}
				cancel()
			}()
		}
		return nil
	}
	be.mu.Lock()
	be.sessions[sess.id] = sess
	be.mu.Unlock()

	resp, err := be.AgentRun(ctx, AgentRunRequest{
		SessionID:  sess.id,
		AgentID:    "codex",
		Prompt:     "decode file",
		TimeoutSec: 5,
	})
	if err != nil {
		t.Fatalf("AgentRun timeout returned error instead of structured timeout map: %v", err)
	}
	if timedOut, _ := resp["timed_out"].(bool); !timedOut {
		t.Fatalf("expected timed_out=true, got %+v", resp)
	}
	if resp["remote_session_id"] != "conv-timeout-1" || resp["status"] != "Decoding file" {
		t.Fatalf("expected progress metadata on timeout, got %+v", resp)
	}
	if resp["thinking"] != "Checking base64 layer" || resp["partial_output"] != "Partial decoded text" {
		t.Fatalf("expected thinking and partial_output on timeout, got %+v", resp)
	}
	tools, _ := resp["tools"].([]map[string]any)
	if len(tools) != 1 || tools[0]["name"] != "Read" {
		t.Fatalf("expected tool telemetry on timeout, got %+v", resp["tools"])
	}
}

func TestEnsureSessionRejectsCanonicalPINPolicyWithoutExplicitConnect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": "user-1", "email": "tester@example.com"},
			})
		case "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"devices": []client.Device{
					{ID: "pin-host-1", Name: "LabPINHost", Platform: "linux", Role: "target", Online: true, AuthPolicy: "pin"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	am := newTestAuthManagerForURL(t, srv.URL, true)
	be := newTestLiveBackendWithAuth(t, am, nil, false)

	_, err := be.ResolveSessionID(context.Background(), "", "pin-host-1", "", protocol.SessionKindDesktop, false)
	if err == nil {
		t.Fatal("expected ResolveSessionID to reject auth_policy=pin without explicit deskpeer_connect")
	}
	if !strings.Contains(err.Error(), "requires an unattended PIN") {
		t.Fatalf("unexpected error for auth_policy=pin: %v", err)
	}
}
