package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/unattended"
)

type staticPrompter struct {
	allowed bool
	err     error
}

func (p staticPrompter) Ask(context.Context, consent.Request) (consent.Decision, error) {
	if p.err != nil {
		return consent.Decision{}, p.err
	}
	return consent.Decision{Allowed: p.allowed, Permissions: protocol.DefaultAttendedPermissions()}, nil
}

func TestAttendedApprovalSendsAcceptOrReject(t *testing.T) {
	for _, tc := range []struct {
		name     string
		allowed  bool
		wantType protocol.Type
	}{
		{name: "accept", allowed: true, wantType: protocol.TypeSessionAccept},
		{name: "reject", allowed: false, wantType: protocol.TypeSessionReject},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, signalConn, closeServer := newTestSignalPair(t)
			defer closeServer()

			target, err := identity.Generate()
			if err != nil {
				t.Fatal(err)
			}
			target.DeviceID = "target-1"
			a := &agent{
				identity: target,
				gate:     unattended.NewGate(),
				prompter: staticPrompter{allowed: tc.allowed},
				pending:  make(map[string]*pendingApproval),
				log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			a.setSignalConn(signalConn)
			request, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-1", "controller-1", "target-1", protocol.SessionRequestPayload{
				Mode: protocol.SessionModeAttended,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.handleRequest(request); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			messageType, data, err := serverConn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if messageType != websocket.MessageText {
				t.Fatalf("message type = %v", messageType)
			}
			var reply protocol.Envelope
			if err := json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			if reply.Type != tc.wantType {
				t.Fatalf("reply type = %s, want %s", reply.Type, tc.wantType)
			}
		})
	}
}

func TestTrustedRequestAutoAccepts(t *testing.T) {
	serverConn, signalConn, closeServer := newTestSignalPair(t)
	defer closeServer()

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"
	a := &agent{
		identity: target,
		gate:     unattended.NewGate(),
		pending:  make(map[string]*pendingApproval),
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)
	request, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-1", "controller-1", "target-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleRequest(request); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	messageType, data, err := serverConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if messageType != websocket.MessageText {
		t.Fatalf("message type = %v", messageType)
	}
	var reply protocol.Envelope
	if err := json.Unmarshal(data, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != protocol.TypeSessionAccept || reply.SessionID != "session-1" {
		t.Fatalf("reply = %#v", reply)
	}
	_, permissions := a.takePendingForOffer("session-1", "controller-1")
	if !permissions.Screen || !permissions.Mouse || permissions.AudioMic {
		t.Fatalf("permissions = %#v", permissions)
	}
}

func newTestSignalPair(t *testing.T) (*websocket.Conn, *client.SignalConn, func()) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"deskpeer.v1"}})
		if err != nil {
			return
		}
		accepted <- conn
		<-done
		_ = conn.Close(websocket.StatusNormalClosure, "test done")
	}))
	cli := client.New(server.URL)
	cli.SetTokens("test-token", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	signalConn, err := cli.DialSignal(ctx)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	select {
	case serverConn := <-accepted:
		return serverConn, signalConn, func() {
			close(done)
			server.Close()
		}
	case <-ctx.Done():
		_ = signalConn.Close()
		server.Close()
		t.Fatal("timed out waiting for test websocket")
		return nil, nil, func() {}
	}
}

func TestUnattendedRequestSendsAcceptOrReject(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pin       string
		wantType  protocol.Type
		wantError bool
	}{
		{name: "correct", pin: "012345", wantType: protocol.TypeSessionAccept},
		{name: "wrong", pin: "654321", wantType: protocol.TypeSessionReject, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, signalConn, closeServer := newTestSignalPair(t)
			defer closeServer()

			target, err := identity.Generate()
			if err != nil {
				t.Fatal(err)
			}
			target.DeviceID = "target-1"
			bundle, err := target.PublicBundle()
			if err != nil {
				t.Fatal(err)
			}
			statePath := filepath.Join(t.TempDir(), "unattended.json")
			if err := unattended.SetPassword(statePath, "012345"); err != nil {
				t.Fatal(err)
			}
			encrypted, err := securemsg.Encrypt(bundle, []byte(tc.pin), securemsg.SessionContext("session-1", "controller-1", "target-1"))
			if err != nil {
				t.Fatal(err)
			}
			a := &agent{
				identity:  target,
				gate:      unattended.NewGate(),
				statePath: statePath,
				pending:   make(map[string]*pendingApproval),
				log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			a.setSignalConn(signalConn)
			request, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-1", "controller-1", "target-1", protocol.SessionRequestPayload{
				Mode:       protocol.SessionModeUnattended,
				Unattended: encrypted,
			})
			if err != nil {
				t.Fatal(err)
			}
			err = a.handleRequest(request)
			if tc.wantError && err == nil {
				t.Fatal("expected request error")
			}
			if !tc.wantError && err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			messageType, data, err := serverConn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if messageType != websocket.MessageText {
				t.Fatalf("message type = %v", messageType)
			}
			var reply protocol.Envelope
			if err := json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			if reply.Type != tc.wantType {
				t.Fatalf("reply type = %s, want %s", reply.Type, tc.wantType)
			}
		})
	}
}

func TestHandleOfferFailureAfterAcceptSendsReject(t *testing.T) {
	serverConn, signalConn, closeServer := newTestSignalPair(t)
	defer closeServer()

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"
	iceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"unauthorized","message":"expired"}}`, http.StatusUnauthorized)
	}))
	defer iceServer.Close()
	c := client.New(iceServer.URL)
	c.SetTokens("bad-token", "")

	a := &agent{
		client:   c,
		identity: target,
		gate:     unattended.NewGate(),
		pending:  make(map[string]*pendingApproval),
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)
	req, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-1", "controller-1", "target-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleRequest(req); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, _, err := serverConn.Read(ctx); err != nil {
		t.Fatal(err)
	}

	offer, err := protocol.NewEnvelope(protocol.TypeSignalOffer, "session-1", "controller-1", "target-1", protocol.SignalPayload{
		Type: "offer",
		SDP:  "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleOffer(offer); err == nil {
		t.Fatal("expected handleOffer error when ICE returns 401")
	}

	_, data, err := serverConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var reply protocol.Envelope
	if err := json.Unmarshal(data, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != protocol.TypeSessionReject || reply.SessionID != "session-1" {
		t.Fatalf("reply = %#v, want session.reject", reply)
	}
	var payload protocol.SessionAcceptPayload
	if err := reply.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Accepted || !strings.Contains(payload.Reason, "authentication expired") {
		t.Fatalf("reject payload = %#v", payload)
	}
}

func TestHandleICERoutesBySessionIDAndBuffersBeforeOffer(t *testing.T) {
	peer, err := session.New(client.ICECredentials{})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()

	a := &agent{
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		pending: map[string]*pendingApproval{
			"session-other": {controllerID: "controller-2", approved: true, expiresAt: time.Now().Add(time.Minute)},
		},
	}
	active := &liveSession{agent: a, id: "session-active", peer: peer}
	a.current = active

	otherICE, err := protocol.NewEnvelope(protocol.TypeSignalICE, "session-other", "controller-2", "target-1", protocol.ICEPayload{Candidate: "candidate:1 1 udp 1 127.0.0.1 9 typ host"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleICE(otherICE); err != nil {
		t.Fatalf("handleICE other session: %v", err)
	}
	if got := len(a.pending["session-other"].ice); got != 1 {
		t.Fatalf("pending other session ICE = %d, want 1", got)
	}

	activeICE, err := protocol.NewEnvelope(protocol.TypeSignalICE, "session-active", "controller-1", "target-1", protocol.ICEPayload{Candidate: "candidate:2 1 udp 1 127.0.0.1 10 typ host"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleICE(activeICE); err != nil {
		t.Fatalf("handleICE active session pre-offer: %v", err)
	}
	if got := len(active.pendingRemoteICE); got != 1 {
		t.Fatalf("buffered active ICE = %d, want 1", got)
	}
}
