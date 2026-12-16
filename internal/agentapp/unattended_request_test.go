package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/unattended"
)

func readAgentReplyEnvelope(t *testing.T, serverConn *websocket.Conn) protocol.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mt, data, err := serverConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mt != websocket.MessageText {
		t.Fatalf("message type = %v, want text", mt)
	}
	var env protocol.Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestHandleUnattendedRequestExternalPolicyAndIsolation(t *testing.T) {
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
	const pin = "012345"
	if err := unattended.SetPassword(statePath, pin); err != nil {
		t.Fatal(err)
	}

	newAgent := func(t *testing.T) (*agent, *websocket.Conn, func()) {
		t.Helper()
		serverConn, signalConn, closeServer := newTestSignalPair(t)
		a := &agent{
			identity:  target,
			gate:      unattended.NewGate(),
			statePath: statePath,
			pending:   make(map[string]*pendingApproval),
			log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.setSignalConn(signalConn)
		return a, serverConn, closeServer
	}

	// 1. External guest-* succeeds when allow_external=true, and NEVER marks autoUnlockTrusted.
	a1, sc1, close1 := newAgent(t)
	defer close1()
	guestID := "guest-ext-1"
	encGuest1, err := securemsg.Encrypt(bundle, []byte(pin), securemsg.SessionContext("sess-ext-ok", guestID, target.DeviceID))
	if err != nil {
		t.Fatal(err)
	}
	req1, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-ext-ok", guestID, target.DeviceID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: encGuest1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a1.handleRequest(req1); err != nil {
		t.Fatalf("external unattended request when allowed failed: %v", err)
	}
	reply1 := readAgentReplyEnvelope(t, sc1)
	if reply1.Type != protocol.TypeSessionAccept {
		t.Fatalf("reply1 type = %s, want session.accept", reply1.Type)
	}
	if a1.takeSessionAutoUnlockTrusted("sess-ext-ok", guestID) {
		t.Fatal("guest- controller must never be marked autoUnlockTrusted")
	}
	a1.approvalMu.Lock()
	pendingExt := a1.pending["sess-ext-ok"]
	a1.approvalMu.Unlock()
	if pendingExt == nil || pendingExt.trusted {
		t.Fatalf("external pending approval should have trusted=false, got %+v", pendingExt)
	}

	// 2. Disable external access via CLI helper: external guest-* fails with ErrExternalDisabled
	// and does not consume failure attempts, while same-account controller still succeeds.
	t.Setenv("DESKPEER_UNATTENDED_PATH", statePath)
	if err := runUnattendedCommand([]string{"allow-external", "off"}); err != nil {
		t.Fatalf("CLI allow-external off failed: %v", err)
	}

	a2, sc2, close2 := newAgent(t)
	defer close2()
	for i := 0; i < 6; i++ {
		sid := "sess-ext-disabled-" + string(rune('a'+i))
		enc, err := securemsg.Encrypt(bundle, []byte(pin), securemsg.SessionContext(sid, guestID, target.DeviceID))
		if err != nil {
			t.Fatal(err)
		}
		req, err := protocol.NewEnvelope(protocol.TypeSessionRequest, sid, guestID, target.DeviceID, protocol.SessionRequestPayload{
			Mode:       protocol.SessionModeUnattended,
			Unattended: enc,
		})
		if err != nil {
			t.Fatal(err)
		}
		err = a2.handleRequest(req)
		if !errors.Is(err, unattended.ErrExternalDisabled) {
			t.Fatalf("attempt %d error = %v, want ErrExternalDisabled", i, err)
		}
		reply := readAgentReplyEnvelope(t, sc2)
		if reply.Type != protocol.TypeSessionReject {
			t.Fatalf("attempt %d reply type = %s, want session.reject", i, reply.Type)
		}
		var rejectPayload protocol.SessionAcceptPayload
		if err := reply.DecodePayload(&rejectPayload); err != nil {
			t.Fatal(err)
		}
		if rejectPayload.Reason != "External unattended access is disabled on this device." {
			t.Fatalf("reject reason = %q", rejectPayload.Reason)
		}
	}
	// External gate bucket must still allow attempts once re-enabled because ErrExternalDisabled did not count as PIN failure.
	if err := a2.gate.BeginAttemptFor(true); err != nil {
		t.Fatalf("ErrExternalDisabled should not increment external lockout counter: %v", err)
	}

	// Same-account controller succeeds even while allow_external=false, and marks autoUnlockTrusted.
	ownerCtrl := "ctrl-owner-1"
	encOwner, err := securemsg.Encrypt(bundle, []byte(pin), securemsg.SessionContext("sess-owner-ok", ownerCtrl, target.DeviceID))
	if err != nil {
		t.Fatal(err)
	}
	reqOwner, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-owner-ok", ownerCtrl, target.DeviceID, protocol.SessionRequestPayload{
		Mode:       protocol.SessionModeUnattended,
		Unattended: encOwner,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a2.handleRequest(reqOwner); err != nil {
		t.Fatalf("same-account unattended request failed when allow_external=false: %v", err)
	}
	replyOwner := readAgentReplyEnvelope(t, sc2)
	if replyOwner.Type != protocol.TypeSessionAccept {
		t.Fatalf("owner reply type = %s, want session.accept", replyOwner.Type)
	}
	if !a2.takeSessionAutoUnlockTrusted("sess-owner-ok", ownerCtrl) {
		t.Fatal("same-account unattended request should mark autoUnlockTrusted")
	}
	a2.approvalMu.Lock()
	pendingOwner := a2.pending["sess-owner-ok"]
	a2.approvalMu.Unlock()
	if pendingOwner == nil || !pendingOwner.trusted {
		t.Fatalf("same-account pending approval should have trusted=true, got %+v", pendingOwner)
	}
}
