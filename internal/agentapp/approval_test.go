package agentapp

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestPendingApprovalKeepsOfferAndICE(t *testing.T) {
	a := &agent{pending: map[string]*pendingApproval{
		"session-1": {controllerID: "controller-1", permissions: protocol.Permissions{Screen: true, Mouse: true}},
	}}
	offer, err := protocol.NewEnvelope(protocol.TypeSignalOffer, "session-1", "controller-1", "target-1", protocol.SignalPayload{Type: "offer", SDP: "v=0"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.holdOfferForApproval(offer) {
		t.Fatal("offer was not held")
	}
	ice, err := protocol.NewEnvelope(protocol.TypeSignalICE, "session-1", "controller-1", "target-1", protocol.ICEPayload{Candidate: "candidate"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.holdICEForApproval(ice) {
		t.Fatal("ICE was not held")
	}
	got, permissions := a.takePendingForOffer("session-1", "controller-1")
	if len(got) != 1 || got[0].Type != protocol.TypeSignalICE {
		t.Fatalf("ICE = %#v", got)
	}
	if !permissions.Screen || !permissions.Mouse || permissions.Keyboard {
		t.Fatalf("permissions = %#v", permissions)
	}
	if _, ok := a.pending["session-1"]; ok {
		t.Fatal("pending approval was not removed")
	}
	if a.holdOfferForApproval(offer) {
		t.Fatal("removed approval accepted an offer")
	}
}

func TestCancelApprovalClearsPendingState(t *testing.T) {
	canceled := false
	a := &agent{
		pending: map[string]*pendingApproval{
			"session-1": {controllerID: "controller-1"},
		},
		approvalBusy:    true,
		approvalSession: "session-1",
		approvalCancel:  func() { canceled = true },
	}
	a.cancelApproval("session-1")
	if !canceled {
		t.Fatal("approval context was not canceled")
	}
	if a.approvalBusy {
		t.Fatal("approvalBusy was not cleared")
	}
	if a.approvalSession != "" || a.approvalCancel != nil {
		t.Fatalf("approval state = %q / %v", a.approvalSession, a.approvalCancel)
	}
	if _, ok := a.pending["session-1"]; ok {
		t.Fatal("pending approval was not removed")
	}
}

func TestCancelAllApprovalsClearsPendingState(t *testing.T) {
	a := &agent{
		pending:         map[string]*pendingApproval{"session-1": &pendingApproval{}},
		approvalBusy:    true,
		approvalSession: "session-1",
		approvalCancel:  func() {},
	}
	a.cancelApproval("")
	if a.approvalBusy {
		t.Fatal("approvalBusy was not cleared")
	}
	if len(a.pending) != 0 {
		t.Fatalf("pending = %#v", a.pending)
	}
}

type blockingTestPrompter struct {
	started chan string
}

func (p *blockingTestPrompter) Ask(ctx context.Context, req consent.Request) (consent.Decision, error) {
	if p.started != nil {
		select {
		case p.started <- req.SessionID:
		default:
		}
	}
	<-ctx.Done()
	return consent.Decision{}, ctx.Err()
}

func TestAttendedApprovalSameControllerReplacesPendingOtherControllerRejected(t *testing.T) {
	_, signalConn, closeServer := newTestSignalPair(t)
	defer closeServer()

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"
	prompter := &blockingTestPrompter{started: make(chan string, 4)}
	a := &agent{
		identity: target,
		gate:     unattended.NewGate(),
		prompter: prompter,
		pending:  make(map[string]*pendingApproval),
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)
	defer a.cancelApproval("")

	env1, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-1", "controller-1", "target-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeAttended,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.startAttendedApprovalWithPayload(env1, protocol.SessionRequestPayload{Mode: protocol.SessionModeAttended}); err != nil {
		t.Fatalf("first request failed: %v", err)
	}
	select {
	case got := <-prompter.started:
		if got != "session-1" {
			t.Fatalf("started session = %q, want session-1", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first prompt")
	}

	// Same controller retries with a new session ID: must replace cleanly without returning pending error.
	env2, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-2", "controller-1", "target-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeAttended,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.startAttendedApprovalWithPayload(env2, protocol.SessionRequestPayload{Mode: protocol.SessionModeAttended}); err != nil {
		t.Fatalf("same-controller replacement failed: %v", err)
	}
	select {
	case got := <-prompter.started:
		if got != "session-2" {
			t.Fatalf("started replacement session = %q, want session-2", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for replacement prompt")
	}

	// Different controller while session-2 is pending must still be rejected.
	env3, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "session-3", "controller-other", "target-1", protocol.SessionRequestPayload{
		Mode: protocol.SessionModeAttended,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = a.startAttendedApprovalWithPayload(env3, protocol.SessionRequestPayload{Mode: protocol.SessionModeAttended})
	if err == nil || err.Error() != "remote approval is already pending" {
		t.Fatalf("other-controller err = %v, want remote approval is already pending", err)
	}
}
