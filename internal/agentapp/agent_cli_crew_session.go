package agentapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (s *liveSession) handleAgentCrewStart(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, msg.RunID, msg.AgentID, "forbidden", "Agent Crew orchestration is restricted to the trusted account owner.")
		return
	}
	sanitizedMode, sanitizedPolicy, modeErr := s.sanitizeAgentModeAndPolicy(msg.Mode, msg.ApprovalPolicy, nil)
	if modeErr != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, msg.AgentID, agentCLIErrorCode(modeErr), modeErr.Error())
		return
	}
	policy, coordAgent, realCwd, err := s.resolveAgentAndCwd(msg.AgentID, msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	if !coordAgent.SupportsStream {
		s.sendAgentError(msg.RequestID, msg.RunID, coordAgent.ID, "stream_not_supported", "Crew Coordinator requires a stream-capable AI Agent CLI.")
		return
	}
	stagedAttachments, attErr := s.resolveStagedAttachments(msg.AttachmentIDs, realCwd)
	if attErr != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, coordAgent.ID, "attachment_not_found", attErr.Error())
		return
	}
	objective := strings.TrimSpace(msg.Prompt)
	if objective == "" && len(stagedAttachments) > 0 {
		objective = "📎 " + stagedAttachments[0].Name
	}

	detectCtx, detectCancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	detected := s.agent.detectAgentCLIs(detectCtx, policy, false)
	detectCancel()

	allowedPool := resolveCrewAllowedAgentsPool(detected, coordAgent, msg.AllowedAgents)
	allowedIDs := make([]string, 0, len(allowedPool))
	for _, ag := range allowedPool {
		allowedIDs = append(allowedIDs, ag.ID)
	}

	crewMgr := s.agent.ensureAgentCrewManager()
	if _, lErr := crewMgr.ensureLoopbackServer(); lErr != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, coordAgent.ID, "internal_error", lErr.Error())
		return
	}

	crewID := strings.TrimSpace(msg.CrewID)
	if crewID == "" {
		crewID = "crew-" + protocol.NewID()[:10]
	}
	if existing, exists := crewMgr.Get(crewID); exists && !isTerminalCrewStatus(existing.summary.Status) {
		s.sendAgentError(msg.RequestID, msg.RunID, coordAgent.ID, "run_already_active", "crew_id is already active")
		return
	}

	baseRef := resolveInitialCrewBaseRef(s.sessionContext(), realCwd, policy.AllowedRoots)
	maxPar := clampCrewMaxParallel(msg.MaxParallel)
	coordRunID := firstNonEmptyCrew(msg.RunID, msg.TaskID, "coord-"+crewID)
	coordTaskID := firstNonEmptyCrew(msg.TaskID, msg.RunID, "coord-"+crewID)

	runCtx, runCancel := context.WithCancel(s.agent.backgroundContext())
	taskMgr := s.agent.ensureAgentTaskManager()
	coordTask, coordTaskCtx, tErr := taskMgr.CreateTask(
		runCtx,
		coordTaskID,
		coordRunID,
		coordAgent.ID,
		coordAgent.Name,
		realCwd,
		msg.ConversationID,
		"[Crew] "+objective,
		sanitizedMode,
		sanitizedPolicy,
		s.id,
		false,
	)
	if tErr != nil {
		runCancel()
		code := "task_limit"
		if errors.Is(tErr, errAgentConversationBusy) || errors.Is(tErr, errAgentTaskIDBusy) {
			code = "run_already_active"
		}
		s.sendAgentError(msg.RequestID, coordRunID, coordAgent.ID, code, tErr.Error())
		return
	}
	coordTask.setCrewMetadata(crewID, "coordinator", protocol.AgentCrewRoleCoordinator, nil)
	_, _, _ = coordTask.AttachSubscriber(s.id, 0, true, s.makeTaskSender())

	coordTok, tokErr := crewMgr.mintCapabilityToken(crewID, protocol.AgentCrewRoleCoordinator, "", "coordinator")
	if tokErr != nil {
		runCancel()
		_, _ = taskMgr.CancelTask(coordTaskID, s.id, false)
		s.sendAgentError(msg.RequestID, coordRunID, coordAgent.ID, "internal_error", tokErr.Error())
		return
	}

	s.stopAgentHistoryWatchForConversation(msg.ConversationID)
	now := crewMgr.nowUnix()
	crew := &managedCrewRun{
		mgr: crewMgr,
		id:  crewID,
		summary: protocol.AgentCrewRunSummary{
			CrewID:            crewID,
			Objective:         objective,
			CoordinatorID:     coordAgent.ID,
			CoordinatorName:   coordAgent.Name,
			CoordinatorTaskID: coordTaskID,
			ConversationID:    strings.TrimSpace(msg.ConversationID),
			AllowedAgents:     allowedIDs,
			Cwd:               realCwd,
			BaseRef:           baseRef,
			Status:            protocol.AgentCrewStatusPlanning,
			MaxParallel:       maxPar,
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		taskByID:            make(map[string]*crewTaskNode),
		workerByID:          make(map[string]*crewWorkerNode),
		workerInbox:         make(map[string][]agentcli.OrchMailItem),
		mailLookup:          make(map[string]crewMailOrigin),
		subscribers:         map[*liveSession]struct{}{s: {}},
		ownerSessionID:      s.id,
		realCwd:             realCwd,
		allowedRoots:        append([]string(nil), policy.AllowedRoots...),
		allowedAgents:       allowedPool,
		coordAgent:          coordAgent,
		coordMode:           sanitizedMode,
		coordModel:          strings.TrimSpace(msg.Model),
		coordEffort:         strings.TrimSpace(msg.ReasoningEffort),
		coordApprovalPolicy: sanitizedPolicy,
		coordToken:          coordTok,
		coordTask:           coordTask,
		coordTaskCtx:        coordTaskCtx,
		ctx:                 runCtx,
		cancel:              runCancel,
	}
	if rErr := crewMgr.registerCrew(crew); rErr != nil {
		runCancel()
		crewMgr.revokeCrewTokens(crewID, "")
		_, _ = taskMgr.CancelTask(coordTaskID, s.id, false)
		s.sendAgentError(msg.RequestID, coordRunID, coordAgent.ID, "internal_error", rErr.Error())
		return
	}

	initialPolicyMtime := s.agent.policyFileModTimeNano()
	s.addHostAudit("agent", fmt.Sprintf("已启动 AI Agent Crew 智脑协同（%s）", coordAgent.ID))
	s.publishHostPresence()
	crew.broadcastSnapshot(msg.RequestID)
	crew.spawnCrewGoroutine(func() {
		crew.watchDiskPolicyLoop(initialPolicyMtime)
	})
	crew.spawnCrewGoroutine(func() {
		crew.launchInitialCoordinatorTurn(stagedAttachments)
	})
}

func (s *liveSession) handleAgentCrewList(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgCrewListResult,
			RequestID: msg.RequestID,
			OK:        true,
		})
		return
	}
	filter := strings.TrimSpace(msg.Cwd)
	if filter != "" {
		if _, resolved, err := s.resolveAgentWorkspaceOnly(filter); err == nil {
			filter = resolved
		}
	}
	crews := s.agent.ensureAgentCrewManager().ListSummaries(filter)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgCrewListResult,
		RequestID: msg.RequestID,
		Cwd:       filter,
		OK:        true,
		Crews:     crews,
	})
}

func (s *liveSession) handleAgentCrewAction(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Agent Crew controls are restricted to the trusted account owner.")
		return
	}
	crew, ok := s.agent.ensureAgentCrewManager().Get(msg.CrewID)
	if !ok {
		s.sendAgentError(msg.RequestID, "", "", "crew_not_found", "Crew run not found.")
		return
	}
	crew.addSubscriber(s)
	act := strings.ToLower(strings.TrimSpace(msg.CrewAction))

	switch act {
	case protocol.AgentCrewActionCancel:
		crew.forceCancelInternal("Cancelled by user.", false)
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionStopWorker:
		if _, err := crew.stopCrewWorker(msg.DispatchID); err != nil {
			s.sendAgentError(msg.RequestID, "", "", "worker_not_found", err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionKeepOpen:
		if _, err := crew.toggleCrewWorkerKeepOpen(msg.DispatchID); err != nil {
			s.sendAgentError(msg.RequestID, "", "", "worker_not_found", err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionRelease:
		if _, err := crew.releaseCrewWorker(msg.DispatchID); err != nil {
			s.sendAgentError(msg.RequestID, "", "", "worker_not_found", err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionMergeCheck:
		ctx, cancel := context.WithTimeout(s.sessionContext(), 25*time.Second)
		defer cancel()
		if _, err := crew.runCrewIntegrationMerge(ctx, nil); err != nil {
			s.sendAgentError(msg.RequestID, "", "", "merge_failed", err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionApplyIntegration:
		ctx, cancel := context.WithTimeout(s.sessionContext(), 25*time.Second)
		defer cancel()
		if _, err := crew.applyCrewIntegration(ctx, s.id); err != nil {
			s.sendAgentError(msg.RequestID, "", "", "worktree_error", err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)

	case protocol.AgentCrewActionDiscard:
		crew.discardCrew()
		crew.broadcastSnapshot(msg.RequestID)

	default:
		s.sendAgentError(msg.RequestID, "", "", "invalid_request", fmt.Sprintf("unknown crew_action %q", msg.CrewAction))
	}
}

func (s *liveSession) handleAgentCrewSend(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Agent Crew messaging is restricted to the trusted account owner.")
		return
	}
	crew, ok := s.agent.ensureAgentCrewManager().Get(msg.CrewID)
	if !ok {
		s.sendAgentError(msg.RequestID, "", "", "crew_not_found", "Crew run not found.")
		return
	}
	crew.addSubscriber(s)
	prompt := strings.TrimSpace(msg.Prompt)
	target := strings.TrimSpace(msg.DispatchID)
	if target != "" {
		if _, err := crew.deliverCoordinatorSend(target, prompt, msg.Interrupt, "user"); err != nil {
			s.sendAgentError(msg.RequestID, "", "", crewErrCode(err, "send_failed"), err.Error())
			return
		}
		crew.broadcastSnapshot(msg.RequestID)
		return
	}
	if err := crew.deliverUserMessageToCoordinator(prompt, msg.Interrupt); err != nil {
		s.sendAgentError(msg.RequestID, "", "", crewErrCode(err, "send_failed"), err.Error())
		return
	}
	crew.broadcastSnapshot(msg.RequestID)
}

func (s *liveSession) handleAgentCrewGateResolve(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Resolving Crew gates is restricted to the trusted account owner.")
		return
	}
	crew, ok := s.agent.ensureAgentCrewManager().Get(msg.CrewID)
	if !ok {
		s.sendAgentError(msg.RequestID, "", "", "crew_not_found", "Crew run not found.")
		return
	}
	crew.addSubscriber(s)
	resolution := firstNonEmptyCrew(msg.Message, msg.Prompt, msg.Decision, msg.OptionID, "approved")
	if err := crew.resolveUserDecisionGate(msg.GateID, resolution); err != nil {
		s.sendAgentError(msg.RequestID, "", "", crewErrCode(err, "gate_not_found"), err.Error())
		return
	}
	crew.broadcastSnapshot(msg.RequestID)
}

func resolveCrewAllowedAgentsPool(
	detected []agentcli.DetectedAgent,
	coordAgent agentcli.DetectedAgent,
	requested []string,
) []agentcli.DetectedAgent {
	avail := make([]agentcli.DetectedAgent, 0, len(detected))
	byID := make(map[string]agentcli.DetectedAgent, len(detected))
	for _, ag := range agentcli.EnabledAvailableAgents(detected) {
		if !ag.SupportsStream {
			continue
		}
		avail = append(avail, ag)
		byID[strings.ToLower(ag.ID)] = ag
	}
	if len(requested) > 0 {
		var filtered []agentcli.DetectedAgent
		seen := make(map[string]struct{}, len(requested))
		for _, raw := range requested {
			key := strings.ToLower(strings.TrimSpace(raw))
			if key == "" {
				continue
			}
			if _, dup := seen[key]; dup {
				continue
			}
			if ag, ok := byID[key]; ok {
				seen[key] = struct{}{}
				filtered = append(filtered, ag)
			}
		}
		if len(filtered) > 0 {
			return filtered
		}
	}
	if len(avail) > 0 {
		return avail
	}
	return []agentcli.DetectedAgent{coordAgent}
}

func resolveInitialCrewBaseRef(ctx context.Context, realCwd string, allowedRoots []string) string {
	gCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	st, err := agentcli.GitStatusInfoInRoots(gCtx, realCwd, allowedRoots)
	if err == nil && strings.TrimSpace(st.HeadSHA) != "" {
		return strings.TrimSpace(st.HeadSHA)
	}
	diff, dErr := agentcli.GitDiffInRoots(gCtx, realCwd, "", allowedRoots)
	if dErr == nil && strings.TrimSpace(diff.HeadSHA) != "" {
		return strings.TrimSpace(diff.HeadSHA)
	}
	return "HEAD"
}
