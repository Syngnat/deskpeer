package agentapp

import (
	"fmt"
	"strings"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

// handleAgentManage lets a same-account trusted owner manage host AI Agent
// policy remotely inside an encrypted AI Agent session (toggle built-ins,
// override binary/model/args, add/edit/remove custom ACP/Prompt/PTY agents,
// remove allowed roots, toggle external guest access, or re-detect CLIs).
// External guests and untrusted attended controllers are strictly rejected.
func (s *liveSession) handleAgentManage(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "forbidden", "Only the trusted account owner can manage host AI Agents.")
		return
	}

	action := strings.ToLower(strings.TrimSpace(msg.ManageAction))
	payload := protocol.AgentManagePayload{}
	if msg.ManagePayload != nil {
		payload = *msg.ManagePayload
	}
	if payload.AgentID == "" && strings.TrimSpace(msg.AgentID) != "" {
		payload.AgentID = strings.TrimSpace(msg.AgentID)
	}

	if action == protocol.AgentManageRedetect {
		agentcli.InvalidateDetectCache()
		agentcli.ClearCapabilitiesCache()
		agentcli.ClearModelsCache()
		s.agent.invalidateAgentWorkspacesCache()
		s.agent.invalidateAllSessionsPolicyCheckCache()
		s.sendAgentMsg(protocol.AgentMessage{
			Type:         protocol.AgentMsgManageAgentResult,
			RequestID:    msg.RequestID,
			AgentID:      payload.AgentID,
			ManageAction: action,
			OK:           true,
			Message:      "Re-detected installed AI Agents.",
		})
		s.sendAgentCatalog("", true)
		return
	}

	// Resolve host policy path BEFORE entering Windows user impersonation so
	// WTSQueryUserToken never executes under an impersonated thread.
	policyPath := s.agent.effectiveAgentPolicyPath()
	if winlock.IsRunningAsSystem() && (strings.TrimSpace(policyPath) == "" || winlock.IsSystemProfileDir(policyPath)) {
		s.sendAgentError(msg.RequestID, "", payload.AgentID, "no_active_console_user", agentcli.ErrNoActiveConsoleUser.Error())
		return
	}

	var (
		policy      agentcli.Policy
		statusMsg   string
		errCode     string
		errText     string
		disabledID  string
		removedRoot string
	)

	s.agent.agentPolicyMu.Lock()
	fsErr := agentcli.WithActiveConsoleUserFS(func() error {
		loaded, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			errCode = "policy_error"
			errText = err.Error()
			return err
		}
		policy = loaded

		switch action {
		case protocol.AgentManageToggleAgent:
			if payload.AgentID == "" || payload.Enabled == nil {
				errCode = "invalid_request"
				errText = "agent_id and enabled are required"
				return fmt.Errorf("%s", errText)
			}
			if err := policy.SetAgentEnabled(payload.AgentID, *payload.Enabled); err != nil {
				errCode = "invalid_request"
				errText = err.Error()
				return err
			}
			if *payload.Enabled {
				statusMsg = fmt.Sprintf("Enabled AI Agent %s.", payload.AgentID)
			} else {
				disabledID = strings.ToLower(strings.TrimSpace(payload.AgentID))
				statusMsg = fmt.Sprintf("Disabled AI Agent %s.", payload.AgentID)
			}

		case protocol.AgentManageUpsertOverride:
			enabled := true
			if payload.Enabled != nil {
				enabled = *payload.Enabled
			} else if existing, ok := policy.FindAgentConfig(payload.AgentID); ok {
				enabled = existing.Enabled
			}
			if err := policy.UpsertAgentOverride(agentcli.AgentConfig{
				ID:           payload.AgentID,
				Name:         payload.Name,
				Enabled:      enabled,
				BinaryPath:   payload.BinaryPath,
				DefaultMode:  payload.DefaultMode,
				DefaultModel: payload.DefaultModel,
				ExtraArgs:    payload.ExtraArgs,
			}); err != nil {
				errCode = "invalid_request"
				errText = err.Error()
				return err
			}
			if !enabled {
				disabledID = strings.ToLower(strings.TrimSpace(payload.AgentID))
			}
			statusMsg = fmt.Sprintf("Updated settings for AI Agent %s.", payload.AgentID)

		case protocol.AgentManageUpsertCustom:
			enabled := true
			if payload.Enabled != nil {
				enabled = *payload.Enabled
			}
			if err := policy.UpsertCustomAgent(agentcli.AgentConfig{
				ID:           payload.AgentID,
				Name:         payload.Name,
				Enabled:      enabled,
				BinaryPath:   payload.BinaryPath,
				CustomMode:   payload.CustomMode,
				PromptArgs:   payload.PromptArgs,
				PTYArgs:      payload.PTYArgs,
				ACPArgs:      payload.ACPArgs,
				DefaultMode:  payload.DefaultMode,
				DefaultModel: payload.DefaultModel,
				ExtraArgs:    payload.ExtraArgs,
			}); err != nil {
				errCode = "invalid_request"
				errText = err.Error()
				return err
			}
			if !enabled && strings.TrimSpace(payload.AgentID) != "" {
				disabledID = strings.ToLower(strings.TrimSpace(payload.AgentID))
			}
			statusMsg = fmt.Sprintf("Saved custom AI Agent %s.", payload.Name)

		case protocol.AgentManageRemoveCustom:
			if !policy.RemoveCustomAgent(payload.AgentID) {
				errCode = "not_found"
				errText = fmt.Sprintf("Custom agent %q not found.", payload.AgentID)
				return fmt.Errorf("%s", errText)
			}
			disabledID = strings.ToLower(strings.TrimSpace(payload.AgentID))
			statusMsg = fmt.Sprintf("Removed custom AI Agent %s.", payload.AgentID)

		case protocol.AgentManageSetPolicy:
			if payload.AllowExternalGuest != nil {
				policy.AllowExternalGuest = *payload.AllowExternalGuest
			}
			if payload.PolicyEnabled != nil {
				policy.Enabled = *payload.PolicyEnabled
			}
			statusMsg = "Updated host AI Agent policy."

		case protocol.AgentManageRemoveRoot:
			root := strings.TrimSpace(payload.RootPath)
			if root == "" {
				root = strings.TrimSpace(msg.Cwd)
			}
			if !policy.RemoveAllowedRoot(root) {
				errCode = "not_found"
				errText = "Workspace root not found in policy."
				return fmt.Errorf("%s", errText)
			}
			removedRoot = root
			statusMsg = "Removed workspace root from policy."

		default:
			errCode = "invalid_request"
			errText = fmt.Sprintf("unsupported manage_action %q", action)
			return fmt.Errorf("%s", errText)
		}

		if err := agentcli.SavePolicy(policyPath, policy); err != nil {
			errCode = "policy_error"
			errText = err.Error()
			return err
		}
		return nil
	})
	s.agent.agentPolicyMu.Unlock()

	if fsErr != nil {
		if errCode == "" {
			errCode = agentCLIErrorCode(fsErr)
		}
		if errText == "" {
			errText = fsErr.Error()
		}
		s.sendAgentError(msg.RequestID, "", payload.AgentID, errCode, errText)
		return
	}

	agentcli.InvalidateDetectCache()
	agentcli.ClearCapabilitiesCache()
	agentcli.ClearModelsCache()
	s.agent.invalidateAgentWorkspacesCache()
	s.addHostAudit("agent", statusMsg)
	s.publishHostPresence()
	s.agent.revokeAgentSessionsForPolicyChange(s, policy, disabledID, removedRoot)

	s.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgManageAgentResult,
		RequestID:    msg.RequestID,
		AgentID:      payload.AgentID,
		ManageAction: action,
		OK:           true,
		Message:      statusMsg,
	})
	if policy.Enabled {
		s.sendAgentCatalog("", true)
	}
}

func (a *agent) revokeAgentSessionsForPolicyChange(origin *liveSession, policy agentcli.Policy, disabledAgentID, removedRoot string) {
	if a == nil {
		return
	}
	a.invalidateAllSessionsPolicyCheckCache()
	ownerExpanded := agentcli.ExpandOwnerPolicyForHostDrives(policy, a.effectiveAgentNativeHome(), filetransfer.ListLocalDriveRoots())
	a.purgeParkedPTYsForPolicyChange(policy, ownerExpanded.AllowedRoots, disabledAgentID, removedRoot)
	a.ensureAgentTaskManager().CancelTasksForPolicyChange(policy, ownerExpanded.AllowedRoots, disabledAgentID, removedRoot)
	a.ensureAgentCrewManager().CancelCrewsForPolicyChange(policy, ownerExpanded.AllowedRoots, disabledAgentID, removedRoot)

	seen := make(map[*liveSession]struct{})
	var targets []*liveSession
	if origin != nil {
		seen[origin] = struct{}{}
		targets = append(targets, origin)
	}
	a.mu.Lock()
	for _, ls := range a.sessions {
		if ls != nil {
			if _, ok := seen[ls]; !ok {
				seen[ls] = struct{}{}
				targets = append(targets, ls)
			}
		}
	}
	if a.current != nil {
		if _, ok := seen[a.current]; !ok {
			targets = append(targets, a.current)
		}
	}
	a.mu.Unlock()

	for _, ls := range targets {
		ls.invalidateAgentPolicyCheckCache()
		if !policy.Enabled || (ls.isExternalController() && !policy.AllowExternalGuest) {
			ls.stopActiveAgentWorkload()
			continue
		}
		ls.agentMu.Lock()
		ptyAgent := strings.ToLower(strings.TrimSpace(ls.agentPtyAgentID))
		ptyCwd := strings.TrimSpace(ls.agentPtyCwd)
		ls.agentMu.Unlock()
		if disabledAgentID != "" && ptyAgent == disabledAgentID {
			ls.stopActiveAgentWorkload()
			continue
		}
		if removedRoot != "" && ptyCwd != "" {
			if eff, _, err := ls.loadEffectiveAgentPolicy(); err == nil {
				if _, vErr := agentcli.ValidateWorkspaceDir(ptyCwd, eff.AllowedRoots); vErr != nil {
					ls.stopActiveAgentWorkload()
				}
			}
		}
	}
}
