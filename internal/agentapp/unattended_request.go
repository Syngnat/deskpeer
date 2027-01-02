package agentapp

import (
	"errors"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func (a *agent) handleUnattendedRequest(env protocol.Envelope, payload protocol.SessionRequestPayload, transport string) error {
	if a.gate == nil {
		a.gate = unattended.NewGate()
	}
	external := strings.HasPrefix(env.DeviceID, "guest-") || payload.ExternalGrant
	if err := a.gate.BeginAttemptFor(external); err != nil {
		a.sendReject(env, "Too many attempts. Try again later.")
		return err
	}
	var targetID string
	if a.identity != nil {
		targetID = a.identity.DeviceID
	}
	if err := unattended.VerifyEncryptedForController(a.statePath, a.identity, payload.Unattended, env.SessionID, env.DeviceID, targetID, external); err != nil {
		if errors.Is(err, unattended.ErrExternalDisabled) {
			a.sendReject(env, "External unattended access is disabled on this device.")
			return err
		}
		a.gate.FailedAttemptFor(external)
		a.sendReject(env, "Unattended access is not enabled or the PIN is incorrect.")
		return err
	}
	a.gate.SucceededAttemptFor(external)
	if err := a.validateSessionKindRequest(env, payload); err != nil {
		return err
	}
	sessionKind := protocol.NormalizeSessionKind(payload.SessionKind)
	agentOnly := sessionKind == protocol.SessionKindAgent
	shellOnly := sessionKind == protocol.SessionKindShell
	filesOnly := sessionKind == protocol.SessionKindFiles
	portForwardOnly := sessionKind == protocol.SessionKindPortForward
	if portForwardOnly && (external || payload.ExternalGrant) {
		a.sendReject(env, "External unattended port forwarding is disabled on this device.")
		return errors.New("external unattended port forwarding is disabled")
	}
	if !external && !agentOnly && !shellOnly && !filesOnly && !portForwardOnly {
		a.markSessionAutoUnlockTrusted(env.SessionID, env.DeviceID)
	}
	monitorIdx := -1
	if payload.MonitorIndex != nil {
		monitorIdx = *payload.MonitorIndex
	}
	perms := protocol.AllPermissions()
	if external || payload.ExternalGrant || !a.loadHostPolicySafe().EffectivePortForwardEnabled() {
		perms.PortForward = false
	}
	if agentOnly {
		perms = protocol.AgentOnlyPermissions()
	} else if shellOnly {
		perms = protocol.ShellOnlyPermissions()
	} else if filesOnly {
		perms = protocol.FilesOnlyPermissions()
	} else if portForwardOnly {
		perms = protocol.PortForwardOnlyPermissions()
	} else if payload.RequestedPermissions != nil {
		reqPerms := payload.RequestedPermissions.OrAllWhenEmpty()
		if external || payload.ExternalGrant || !a.loadHostPolicySafe().EffectivePortForwardEnabled() {
			reqPerms.PortForward = false
		}
		if external || payload.ExternalGrant || isViewOnlyPermissions(reqPerms) {
			reqPerms.AgentCLI = false
		} else if reqPerms.AgentCLI {
			if policy, err := a.loadAgentCLIPolicy(); err != nil || !policy.Enabled {
				reqPerms.AgentCLI = false
			}
		}
		perms = reqPerms
	}
	if !agentOnly && !shellOnly && !filesOnly && !portForwardOnly {
		perms = sanitizeClipboardFilesPermission(perms)
	}
	// Insert pending approval metadata BEFORE calling gate.Approve so a
	// pipelined signal.offer arriving concurrently on controlQueue can never
	// pass gate.Consume and observe missing pending metadata.
	a.approvalMu.Lock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingApproval)
	}
	a.pending[env.SessionID] = &pendingApproval{
		controllerID:    env.DeviceID,
		controllerName:  strings.TrimSpace(payload.ControllerName),
		controllerOS:    strings.TrimSpace(payload.ControllerOS),
		controllerEmail: strings.TrimSpace(payload.ControllerEmail),
		transportHint:   transport,
		sessionKind:     sessionKind,
		monitorIndex:    monitorIdx,
		permissions:     perms,
		trusted:         !external && !payload.ExternalGrant,
		externalGrant:   payload.ExternalGrant,
		approved:        true,
		expiresAt:       time.Now().Add(30 * time.Second),
	}
	a.approvalMu.Unlock()
	a.gate.Approve(env.SessionID, env.DeviceID)
	if err := a.acceptApprovedRequest(env, protocol.SessionModeUnattended); err != nil {
		a.gate.Revoke(env.SessionID)
		a.cancelApproval(env.SessionID)
		return err
	}
	return nil
}
