package agentapp

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestUIApprovalPrompterWaitsForDecision(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-approval.json")
	commandPath := filepath.Join(dir, "host-approval-command.json")
	prompter := &uiApprovalPrompter{statePath: statePath, commandPath: commandPath}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan consent.Decision, 1)
	errs := make(chan error, 1)
	go func() {
		decision, err := prompter.Ask(ctx, consent.Request{SessionID: "session-1", ControllerID: "controller-1", TargetID: "target-1", Permissions: protocol.DefaultAttendedPermissions()})
		result <- decision
		errs <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, err := hostsession.LoadApproval(statePath)
		if err == nil && state.SessionID == "session-1" {
			if state.ExpiresAt != 0 {
				t.Fatalf("ExpiresAt = %d, want 0 (no auto-expiry)", state.ExpiresAt)
			}
			if !state.Live(time.Now().Add(time.Hour)) {
				t.Fatal("approval state should remain live without auto-expiry")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("approval state was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	want := protocol.DefaultAttendedPermissions()
	want.Mouse = false
	if err := hostsession.RequestApprovalDecisionWithPermissions(commandPath, "session-1", hostsession.ActionAllow, want); err != nil {
		t.Fatal(err)
	}
	decision := <-result
	if !decision.Allowed || decision.Permissions.Mouse || !decision.Permissions.Keyboard {
		t.Fatalf("decision = %#v", decision)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if _, err := hostsession.LoadApproval(statePath); err == nil {
		t.Fatal("approval state was not cleared")
	}
}

func TestUIApprovalPrompterAgentCLISessionKindAndPermissions(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-approval.json")
	commandPath := filepath.Join(dir, "host-approval-command.json")
	prompter := &uiApprovalPrompter{statePath: statePath, commandPath: commandPath}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan consent.Decision, 1)
	errs := make(chan error, 1)
	go func() {
		decision, err := prompter.Ask(ctx, consent.Request{
			SessionID:    "session-agent-1",
			SessionKind:  protocol.SessionKindAgent,
			ControllerID: "guest-1",
			TargetID:     "target-1",
			Permissions:  protocol.AgentOnlyPermissions(),
		})
		result <- decision
		errs <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, err := hostsession.LoadApproval(statePath)
		if err == nil && state.SessionID == "session-agent-1" {
			if state.SessionKind != protocol.SessionKindAgent || !state.IsAgentCLI() {
				t.Fatalf("state.SessionKind = %q, IsAgentCLI = %v, want agent/true", state.SessionKind, state.IsAgentCLI())
			}
			if state.Permissions != protocol.AgentOnlyPermissions() {
				t.Fatalf("state.Permissions = %#v, want AgentOnlyPermissions", state.Permissions)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent approval state was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := hostsession.RequestApprovalDecisionFull(commandPath, "session-agent-1", hostsession.ActionAllow, protocol.AgentOnlyPermissions(), true); err != nil {
		t.Fatal(err)
	}
	decision := <-result
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("expected agent approval to succeed, got %#v", decision)
	}
	if decision.Permissions != protocol.AgentOnlyPermissions() {
		t.Fatalf("decision.Permissions = %#v, want strict AgentOnlyPermissions (Screen=false)", decision.Permissions)
	}
	if decision.TrustController {
		t.Fatal("Agent CLI UI approval must force TrustController=false")
	}
}

func TestUIApprovalPrompterRejectsViewOnlyForAgentCLI(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-approval.json")
	commandPath := filepath.Join(dir, "host-approval-command.json")
	prompter := &uiApprovalPrompter{statePath: statePath, commandPath: commandPath}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan consent.Decision, 1)
	errs := make(chan error, 1)
	go func() {
		decision, err := prompter.Ask(ctx, consent.Request{
			SessionID:    "session-agent-viewonly",
			SessionKind:  protocol.SessionKindAgent,
			ControllerID: "guest-1",
			TargetID:     "target-1",
			Permissions:  protocol.AgentOnlyPermissions(),
		})
		result <- decision
		errs <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, err := hostsession.LoadApproval(statePath)
		if err == nil && state.SessionID == "session-agent-viewonly" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent approval state was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Simulate an older/malicious UI sending desktop View-Only permissions (Screen=true, AgentCLI=false).
	if err := hostsession.RequestApprovalDecisionFull(commandPath, "session-agent-viewonly", hostsession.ActionAllow, protocol.Permissions{Screen: true}, false); err != nil {
		t.Fatal(err)
	}
	decision := <-result
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatalf("expected view-only approval to be rejected for Agent CLI, got %#v", decision)
	}
}
