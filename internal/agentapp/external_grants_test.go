package agentapp

import (
	"path/filepath"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentExternalGrantApprovalAndLocalTrustEnforcement(t *testing.T) {
	tmp := t.TempDir()
	approvalPath := filepath.Join(tmp, "host-approval.json")
	cmdPath := filepath.Join(tmp, "host-approval-command.json")
	grantsPath := filepath.Join(tmp, "trusted-external-grants.json")
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", approvalPath)
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", cmdPath)
	t.Setenv("DESKPEER_TRUSTED_GRANTS_PATH", grantsPath)

	a := &agent{
		pending: make(map[string]*pendingApproval),
	}
	a.setLocalDeviceID("target-host-1")

	// Unapproved external controller must NOT pass local trusted check.
	if a.isLocallyTrustedExternalUser("user-alice") {
		t.Fatal("expected user-alice not to be trusted before host approval")
	}

	// Simulate incoming grant.request envelope and host approving "trusted".
	reqEnv, err := protocol.NewEnvelope(protocol.TypeGrantRequest, "", "ctrl-alice", "target-host-1", protocol.GrantRequestPayload{
		RequestID:          "greq-100",
		ControllerUserID:   "user-alice",
		ControllerEmail:    "alice@example.com",
		ControllerDeviceID: "ctrl-alice",
		ControllerName:     "Alice Mac",
		ControllerOS:       "darwin",
		Note:               "Keep helping with PC",
		ExpiresAt:          time.Now().Add(30 * time.Second).Unix(),
	})
	if err != nil {
		t.Fatalf("new grant request env: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		a.handleGrantRequest(reqEnv)
	}()

	// Wait for agent to publish approval state file.
	deadline := time.Now().Add(3 * time.Second)
	var state hostsession.ApprovalState
	for time.Now().Before(deadline) {
		st, loadErr := hostsession.LoadApproval(approvalPath)
		if loadErr == nil && st.SessionID == "greq-100" {
			state = st
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !state.IsDeviceGrant() || state.ControllerEmail != "alice@example.com" {
		t.Fatalf("unexpected approval state written by agent: %+v", state)
	}

	// Host approves as permanent trusted access.
	if err := hostsession.RequestGrantDecision(cmdPath, "greq-100", hostsession.ActionAllow, protocol.GrantModeTrusted); err != nil {
		t.Fatalf("RequestGrantDecision: %v", err)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for handleGrantRequest to finish")
	}

	if !a.isLocallyTrustedExternalUser("user-alice") {
		t.Fatal("expected user-alice to be locally trusted after host approved trusted grant")
	}
	if a.isLocallyTrustedExternalUser("user-bob") {
		t.Fatal("user-bob must not be trusted")
	}

	// Removing local trusted grant revokes trust immediately.
	if err := hostsession.RemoveTrustedExternalGrant("", "user-alice"); err != nil {
		t.Fatalf("RemoveTrustedExternalGrant: %v", err)
	}
	if a.isLocallyTrustedExternalUser("user-alice") {
		t.Fatal("expected user-alice trust to be cleared after revocation")
	}
}
