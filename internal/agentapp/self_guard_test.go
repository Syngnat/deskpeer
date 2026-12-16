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
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestAgentRejectsSelfControlFromSameMachineController(t *testing.T) {
	dir := t.TempDir()
	agentIDPath := filepath.Join(dir, "managed-agent-identity.json")
	ctrlIDPath := filepath.Join(dir, "identity.json")

	agentID, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	agentID.DeviceID = "target-self"
	if err := agentID.Save(agentIDPath); err != nil {
		t.Fatal(err)
	}

	ctrlID, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ctrlID.DeviceID = "ctrl-self"
	if err := ctrlID.Save(ctrlIDPath); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DESKPEER_IDENTITY_PATH", agentIDPath)
	t.Setenv("DESKPEER_CONTROLLER_IDENTITY_PATH", "")
	t.Setenv("DESKPEER_ALLOW_SELF_CONTROL", "")

	received := make(chan protocol.Envelope, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"deskpeer.v1"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var env protocol.Envelope
			if json.Unmarshal(data, &env) == nil {
				received <- env
			}
		}
	}))
	defer srv.Close()

	c := client.New(srv.URL)
	c.SetTokens("test-token", "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, err := c.DialSignal(ctx)
	if err != nil {
		t.Fatalf("DialSignal: %v", err)
	}
	defer ws.Close()

	a := &agent{
		client:   c,
		identity: agentID,
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		gate:     unattended.NewGate(),
		pending:  make(map[string]*pendingApproval),
	}
	a.setSignalConn(ws)

	for _, tc := range []struct {
		name       string
		controller string
		mode       string
	}{
		{name: "same machine controller trusted", controller: "ctrl-self", mode: protocol.SessionModeTrusted},
		{name: "same machine controller attended", controller: "ctrl-self", mode: protocol.SessionModeAttended},
		{name: "agent own device id", controller: "target-self", mode: protocol.SessionModeTrusted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-"+tc.mode, tc.controller, "target-self", protocol.SessionRequestPayload{
				Mode: tc.mode,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.handleRequest(req); err == nil {
				t.Fatalf("expected handleRequest to reject %s, got nil error", tc.name)
			}
			select {
			case env := <-received:
				if env.Type != protocol.TypeSessionReject {
					t.Fatalf("sent envelope type = %q, want %q", env.Type, protocol.TypeSessionReject)
				}
				var payload protocol.SessionAcceptPayload
				if err := env.DecodePayload(&payload); err != nil {
					t.Fatalf("decode reject payload: %v", err)
				}
				if !strings.Contains(strings.ToLower(payload.Reason), "itself") {
					t.Fatalf("reject reason = %q, want self-control reason", payload.Reason)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for session.reject")
			}
		})
	}

	t.Run("remote controller is allowed", func(t *testing.T) {
		if a.isSelfControlRequest("ctrl-remote") {
			t.Fatal("expected distinct remote controller ID to be allowed")
		}
	})

	t.Run("DESKPEER_ALLOW_SELF_CONTROL=1 bypasses self guard for loopback testing", func(t *testing.T) {
		t.Setenv("DESKPEER_ALLOW_SELF_CONTROL", "1")
		if a.isSelfControlRequest("ctrl-self") {
			t.Fatal("expected DESKPEER_ALLOW_SELF_CONTROL=1 to bypass self-control guard")
		}
	})
}
