package agentapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func (a *agent) isLocallyTrustedExternalUser(userID string) bool {
	return hostsession.HasTrustedExternalGrant("", userID)
}

func (a *agent) handleGrantRequest(env protocol.Envelope) {
	if a == nil {
		return
	}
	var payload protocol.GrantRequestPayload
	if err := env.DecodePayload(&payload); err != nil {
		if a.log != nil {
			a.log.Warn("invalid grant.request payload", "err", err)
		}
		return
	}
	reqID := strings.TrimSpace(payload.RequestID)
	if reqID == "" {
		return
	}
	now := time.Now().UTC()
	expiresAt := payload.ExpiresAt
	if expiresAt <= now.Unix() {
		expiresAt = now.Add(60 * time.Second).Unix()
	}

	approvalStatePath := hostsession.ApprovalStatePath()
	approvalCmdPath := hostsession.ApprovalCommandPath()
	_ = hostsession.ClearApprovalCommand(approvalCmdPath)
	state := hostsession.ApprovalState{
		Version:         hostsession.Version,
		RequestKind:     "device_grant",
		SessionID:       reqID,
		ControllerID:    strings.TrimSpace(payload.ControllerDeviceID),
		ControllerName:  strings.TrimSpace(payload.ControllerName),
		ControllerEmail: strings.TrimSpace(payload.ControllerEmail),
		ControllerOS:    strings.TrimSpace(payload.ControllerOS),
		TargetID:        a.localDeviceID(),
		Note:            strings.TrimSpace(payload.Note),
		RequestedAt:     now.Unix(),
		ExpiresAt:       expiresAt,
	}
	if err := hostsession.SaveApproval(approvalStatePath, state); err != nil {
		a.sendGrantDecision(reqID, false, "", "Host approval UI unavailable.")
		return
	}
	defer func() {
		_ = hostsession.ClearApproval(approvalStatePath)
	}()

	deadline := time.Unix(expiresAt, 0).UTC()
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			a.sendGrantDecision(reqID, false, "", "Host did not respond in time.")
			return
		case <-ticker.C:
			cmd, err := hostsession.LoadApprovalCommand(approvalCmdPath)
			if err != nil {
				continue
			}
			if cmd.SessionID != reqID {
				continue
			}
			_ = hostsession.ClearApprovalCommand(approvalCmdPath)
			if cmd.Action != hostsession.ActionAllow {
				a.sendGrantDecision(reqID, false, "", "Host declined the add-device request.")
				return
			}
			grantMode := protocol.GrantModeApproval
			if strings.EqualFold(strings.TrimSpace(cmd.GrantMode), protocol.GrantModeTrusted) {
				grantMode = protocol.GrantModeTrusted
				_ = hostsession.UpsertTrustedExternalGrant("", payload.ControllerUserID, payload.ControllerEmail, time.Now().UTC().Unix())
			} else {
				_ = hostsession.RemoveTrustedExternalGrant("", payload.ControllerUserID)
			}
			a.sendGrantDecision(reqID, true, grantMode, "")
			return
		}
	}
}

func (a *agent) sendGrantDecision(requestID string, allowed bool, grantMode, reason string) {
	if a == nil || a.signalConn() == nil {
		return
	}
	reply, err := protocol.NewEnvelope(protocol.TypeGrantDecision, "", a.localDeviceID(), "", protocol.GrantDecisionPayload{
		RequestID: requestID,
		Allowed:   allowed,
		GrantMode: grantMode,
		Reason:    reason,
	})
	if err != nil {
		return
	}
	if err := a.sendSignal(reply); err != nil && !errors.Is(err, context.Canceled) && a.log != nil {
		a.log.Warn("send grant.decision failed", "request_id", requestID, "err", err)
	}
}
