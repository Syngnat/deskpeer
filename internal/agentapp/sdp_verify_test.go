package agentapp

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestAgentRejectsUnsignedOrTamperedOfferFingerprint(t *testing.T) {
	controllerID, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	controllerBundle, err := controllerID.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}
	agentID, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	agentID.DeviceID = "agent-1"

	gate := unattended.NewGate()
	gate.Approve("sess-offer-1", "ctrl-1")
	gate.Approve("sess-offer-2", "ctrl-1")

	a := &agent{
		identity: agentID,
		log:      slog.Default(),
		gate:     gate,
		peerKeys: map[string]string{
			"ctrl-1": controllerBundle,
		},
	}

	offerSDP := "v=0\r\na=fingerprint:sha-256 12:34:56:78\r\n"
	unsignedEnv, err := protocol.NewEnvelope(
		protocol.TypeSignalOffer,
		"sess-offer-1",
		"ctrl-1",
		"agent-1",
		protocol.SignalPayload{Type: "offer", SDP: offerSDP},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleOfferLocked(unsignedEnv); err == nil || !strings.Contains(err.Error(), "DTLS fingerprint") {
		t.Fatalf("expected DTLS fingerprint error for unsigned offer, got %v", err)
	}

	validSig, err := securemsg.SignSDPFingerprint(controllerID, "sess-offer-2", "ctrl-1", "agent-1", "offer", offerSDP)
	if err != nil {
		t.Fatal(err)
	}
	tamperedEnv, err := protocol.NewEnvelope(
		protocol.TypeSignalOffer,
		"sess-offer-2",
		"ctrl-1",
		"agent-1",
		protocol.SignalPayload{
			Type:                 "offer",
			SDP:                  "v=0\r\na=fingerprint:sha-256 AA:BB:CC:DD\r\n",
			FingerprintSignature: validSig,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.handleOfferLocked(tamperedEnv); err == nil || !strings.Contains(err.Error(), "DTLS fingerprint") {
		t.Fatalf("expected DTLS fingerprint error for tampered offer, got %v", err)
	}

	failClosedGate := unattended.NewGate()
	failClosedGate.Approve("sess-offer-3", "ctrl-missing")
	failClosedAgent := &agent{
		client:     client.New("https://127.0.0.1"),
		identity:   agentID,
		log:        slog.Default(),
		gate:       failClosedGate,
		ensureAuth: func(context.Context) error { return nil },
	}
	missingKeyEnv, err := protocol.NewEnvelope(
		protocol.TypeSignalOffer,
		"sess-offer-3",
		"ctrl-missing",
		"agent-1",
		protocol.SignalPayload{Type: "offer", SDP: offerSDP},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := failClosedAgent.handleOfferLocked(missingKeyEnv); err == nil || !strings.Contains(err.Error(), "missing signing key") {
		t.Fatalf("expected missing signing key error, got %v", err)
	}
}
