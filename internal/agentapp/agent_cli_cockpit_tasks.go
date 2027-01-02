package agentapp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (s *liveSession) taskVisibleToSession(t *managedAgentTask) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.isOwnerSession() {
		return true
	}
	return t.externalGuest && t.ownerSessionID == s.id
}

func (s *liveSession) makeTaskSender() func(protocol.AgentMessage) {
	return func(m protocol.AgentMessage) {
		if s == nil || s.isAgentClosed() {
			return
		}
		s.sendAgentMsg(m)
	}
}

func (s *liveSession) handleAgentTaskList(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	tasks := mgr.ListForSession(s.id, !s.isOwnerSession())
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskListResult,
		RequestID: msg.RequestID,
		OK:        true,
		Tasks:     tasks,
	})
}

func (s *liveSession) handleAgentTaskSubscribe(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	t, ok := mgr.Get(msg.TaskID)
	if !ok || !s.taskVisibleToSession(t) {
		s.sendAgentError(msg.RequestID, "", "", "task_not_found", errAgentTaskNotFound.Error())
		return
	}
	s.agentTaskSubMu.Lock()
	defer s.agentTaskSubMu.Unlock()
	t.SubscribeAndReplay(s.id, msg.RequestID, msg.SinceSeq, true, s.isAgentClosed, s.makeTaskSender())
}

func (s *liveSession) handleAgentTaskCancel(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	nonOwner := !s.isOwnerSession()
	sum, err := mgr.CancelTask(msg.TaskID, s.id, nonOwner)
	if err != nil {
		s.sendAgentError(msg.RequestID, msg.TaskID, "", "task_not_found", err.Error())
		return
	}
	if !nonOwner {
		s.agent.ensureAgentCrewManager().notifyTaskOrRunCancelled(&sum, msg.TaskID, "Cancelled by user.")
	}
	s.recordAgentCancelSync(sum.RunID)
}

func (s *liveSession) handleAgentTaskDelete(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	nonOwner := !s.isOwnerSession()
	if err := mgr.DeleteTask(msg.TaskID, s.id, nonOwner); err != nil {
		s.sendAgentError(msg.RequestID, msg.TaskID, "", "task_not_found", err.Error())
		return
	}
	tasks := mgr.ListForSession(s.id, nonOwner)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskListResult,
		RequestID: msg.RequestID,
		TaskID:    msg.TaskID,
		OK:        true,
		Tasks:     tasks,
	})
}

func (s *liveSession) handleAgentHandoff(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	policy, targetAgent, realCwd, err := s.resolveAgentAndCwd(msg.AgentID, msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	sanitizedMode, sanitizedPolicy, modeErr := s.sanitizeAgentModeAndPolicy(msg.Mode, msg.ApprovalPolicy, &targetAgent)
	if modeErr != nil {
		s.sendAgentError(msg.RequestID, "", targetAgent.ID, agentCLIErrorCode(modeErr), modeErr.Error())
		return
	}
	msg.Mode = sanitizedMode
	msg.ApprovalPolicy = sanitizedPolicy
	s.stopAgentHistoryWatchForConversation(msg.ConversationID)
	mgr := s.agent.ensureAgentTaskManager()
	var srcAgentID, srcTitle, srcSummary, srcErr string
	if strings.TrimSpace(msg.SourceTaskID) != "" {
		if srcTask, ok := mgr.Get(msg.SourceTaskID); ok && s.taskVisibleToSession(srcTask) {
			srcTask.mu.Lock()
			srcAgentID = srcTask.summary.AgentID
			srcTitle = srcTask.summary.Title
			srcSummary = srcTask.lastSummaryTxt
			srcErr = srcTask.lastError
			srcTask.mu.Unlock()
		}
	}
	if srcAgentID == "" {
		srcAgentID = strings.TrimSpace(msg.SourceAgentID)
	}
	diffCtx, diffCancel := context.WithTimeout(s.sessionContext(), 8*time.Second)
	diff, _ := agentcli.GitDiffInRoots(diffCtx, realCwd, "", policy.AllowedRoots)
	diffCancel()

	handoffPrompt := agentcli.BuildHandoffPrompt(srcAgentID, srcTitle, srcSummary, msg.Prompt, diff, srcErr)
	newTaskID := strings.TrimSpace(msg.TaskID)
	if newTaskID == "" {
		newTaskID = protocol.NewID()
	}
	runID := strings.TrimSpace(msg.RunID)
	if runID == "" {
		runID = newTaskID
	}
	runMsg := protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      msg.RequestID,
		RunID:          runID,
		TaskID:         newTaskID,
		AgentID:        targetAgent.ID,
		Cwd:            realCwd,
		Prompt:         handoffPrompt,
		Mode:           msg.Mode,
		Model:          msg.Model,
		ApprovalPolicy: msg.ApprovalPolicy,
	}

	task, taskCtx, err := mgr.CreateTask(
		s.agent.backgroundContext(),
		newTaskID,
		runID,
		targetAgent.ID,
		targetAgent.Name,
		realCwd,
		"",
		"Handoff -> "+targetAgent.Name,
		msg.Mode,
		msg.ApprovalPolicy,
		s.id,
		!s.isOwnerSession(),
	)
	if err != nil {
		code := "task_limit"
		if errors.Is(err, errAgentConversationBusy) || errors.Is(err, errAgentTaskIDBusy) {
			code = "run_already_active"
		}
		s.sendAgentError(msg.RequestID, runID, targetAgent.ID, code, err.Error())
		return
	}
	task.SetPromptContext(handoffPrompt, nil)
	sum, _, _ := task.AttachSubscriber(s.id, 0, true, s.makeTaskSender())
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHandoffResult,
		RequestID: msg.RequestID,
		TaskID:    newTaskID,
		RunID:     runID,
		AgentID:   targetAgent.ID,
		Cwd:       realCwd,
		Prompt:    handoffPrompt,
		Task:      &sum,
	})
	if !s.spawnAgentWorker(func() {
		s.executeManagedTaskRun(task, taskCtx, mgr, runMsg, policy, targetAgent, realCwd, nil)
	}) {
		_, _ = mgr.CancelTask(newTaskID, s.id, !s.isOwnerSession())
	}
}

func (s *liveSession) handleAgentCrossReview(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	detected := s.agent.detectAgentCLIs(ctx, policy, false)
	cancel()

	reviewer, err := agentcli.PickCrossReviewAgent(detected, msg.AgentID, msg.SourceAgentID)
	if err != nil {
		code := agentCLIErrorCode(err)
		if errors.Is(err, agentcli.ErrNoReviewerAvailable) {
			code = "no_reviewer_available"
		}
		s.sendAgentError(msg.RequestID, "", msg.AgentID, code, err.Error())
		return
	}

	diffCtx, diffCancel := context.WithTimeout(s.sessionContext(), 10*time.Second)
	diff, diffErr := agentcli.GitDiffInRoots(diffCtx, realCwd, "", policy.AllowedRoots)
	diffCancel()
	if diffErr != nil && !errors.Is(diffErr, agentcli.ErrNotGitRepo) {
		s.sendAgentError(msg.RequestID, "", reviewer.ID, agentCLIErrorCode(diffErr), diffErr.Error())
		return
	}

	reviewPrompt := agentcli.BuildCrossReviewPrompt(diff, msg.Prompt)
	reviewMode := agentcli.CrossReviewReadOnlyMode(reviewer.Kind)
	reviewRunID := "review-" + protocol.NewID()[:12]

	reviewCtx, reviewCancel := context.WithTimeout(s.sessionContext(), 3*time.Minute)
	defer reviewCancel()
	runner := agentcli.NewRunner()
	defer runner.Close()

	var reviewRevoked atomic.Bool
	stopPolicyWatch := make(chan struct{})
	policyWatchDone := make(chan struct{})
	go func() {
		defer close(policyWatchDone)
		interval := agentPolicyWatchInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopPolicyWatch:
				return
			case <-reviewCtx.Done():
				return
			case <-s.done:
				return
			case <-ticker.C:
				if !s.checkManagedWorkloadPolicyCtx(reviewCtx, reviewCancel, msg.RequestID, "", reviewer.ID, realCwd, &reviewRevoked, false) {
					return
				}
			}
		}
	}()

	var textBuf strings.Builder
	var textMu sync.Mutex
	start := time.Now()
	_, runErr := runner.RunStream(reviewCtx, agentcli.StreamRunRequest{
		RunID:        reviewRunID,
		Agent:        reviewer,
		Cwd:          realCwd,
		AllowedRoots: policy.AllowedRoots,
		HomeDir:      s.agent.agentNativeHome,
		Prompt:       reviewPrompt,
		Mode:         reviewMode,
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if reviewRevoked.Load() {
				return
			}
			if !s.checkManagedWorkloadPolicyCtx(reviewCtx, reviewCancel, msg.RequestID, "", reviewer.ID, realCwd, &reviewRevoked, true) {
				return
			}
			if ev.Kind == protocol.AgentEventTextDelta && ev.Text != "" {
				textMu.Lock()
				textBuf.WriteString(ev.Text)
				textMu.Unlock()
			}
		},
	})
	close(stopPolicyWatch)
	<-policyWatchDone
	if reviewRevoked.Load() {
		return
	}
	if runErr != nil {
		s.sendAgentError(msg.RequestID, "", reviewer.ID, agentCLIErrorCode(runErr), runErr.Error())
		return
	}
	textMu.Lock()
	rawOut := textBuf.String()
	textMu.Unlock()

	result := agentcli.ParseReviewResult(reviewer, rawOut, time.Since(start).Milliseconds())
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgReviewResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		AgentID:   reviewer.ID,
		Review:    &result,
	})
}

func (s *liveSession) executeManagedTaskRun(
	task *managedAgentTask,
	taskCtx context.Context,
	mgr *agentTaskManager,
	msg protocol.AgentMessage,
	policy agentcli.Policy,
	resolvedAgent agentcli.DetectedAgent,
	realCwd string,
	stagedAttachments []agentcli.StagedAttachment,
) {
	runID := task.summary.RunID
	task.SetPromptContext(msg.Prompt, stagedAttachments)
	// 1. Check Graded Shield approval gate before creating checkpoint / spawning.
	if aprReq, need := agentcli.EvaluateRunApproval(msg.ApprovalPolicy, msg.Mode, msg.Prompt); need {
		task.UpdateStatus(mgr, protocol.AgentTaskStatusAwaitingApproval, "", aprReq)
		dec, aErr := task.broker.Request(taskCtx, *aprReq, func(req protocol.AgentApprovalRequest) {
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:     protocol.AgentEventApprovalRequest,
				Approval: &req,
			})
		})
		if aErr != nil {
			resolved := *aprReq
			resolved.Decision = dec
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:     protocol.AgentEventApprovalResolved,
				Approval: &resolved,
			})
			status := protocol.AgentTaskStatusError
			if errors.Is(aErr, context.Canceled) {
				status = protocol.AgentTaskStatusCancelled
			}
			task.UpdateStatus(mgr, status, aErr.Error(), nil)
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:   protocol.AgentEventTurnDone,
				Status: status,
				Error:  aErr.Error(),
			})
			return
		}
		task.UpdateStatus(mgr, protocol.AgentTaskStatusRunning, "", nil)
	}

	// 2. Create lightweight non-polluting pre-turn Git checkpoint.
	task.EmitEvent(mgr, protocol.AgentStreamEvent{
		Kind:   protocol.AgentEventStatus,
		Status: "Preparing workspace checkpoint…",
	})
	cpID := "cp-" + runID
	cpCtx, cpCancel := context.WithTimeout(taskCtx, 8*time.Second)
	var cpObj *agentcli.GitCheckpoint
	if cp, cpErr := agentcli.CreateGitCheckpoint(cpCtx, realCwd, cpID); cpErr == nil && cp != nil {
		cp.OwnerSessionID = task.ownerSessionID
		cp.ExternalGuest = task.externalGuest
		mgr.checkpoints.Put(cp)
		cpObj = cp
	} else {
		cpID = ""
	}
	cpCancel()

	// 3. Execute CLI in an isolated Runner so concurrent background tasks work.
	runner := agentcli.NewRunner()
	defer runner.Close()

	var runRevoked atomic.Bool
	var turnDoneMu sync.Mutex
	var pendingTurnDone *protocol.AgentStreamEvent
	cancelManagedTask := func() {
		_, _ = mgr.CancelTask(task.summary.TaskID, task.ownerSessionID, task.externalGuest)
	}

	stopPolicyWatch := make(chan struct{})
	policyWatchDone := make(chan struct{})
	go func() {
		defer close(policyWatchDone)
		interval := agentPolicyWatchInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopPolicyWatch:
				return
			case <-taskCtx.Done():
				return
			case <-s.agent.backgroundContext().Done():
				return
			case <-ticker.C:
				if !s.checkManagedWorkloadPolicyCtx(taskCtx, cancelManagedTask, msg.RequestID, runID, resolvedAgent.ID, realCwd, &runRevoked, false) {
					return
				}
			}
		}
	}()

	effectiveMode := strings.TrimSpace(msg.Mode)
	if effectiveMode == "" {
		effectiveMode = strings.TrimSpace(resolvedAgent.DefaultMode)
	}
	if s.isOwnerSession() && !task.externalGuest && s.agent != nil {
		s.agent.purgeParkedPTYsForRun(resolvedAgent.ID, realCwd, realCwd, msg.ConversationID)
	}
	agentDisplayName := strings.TrimSpace(resolvedAgent.Name)
	if agentDisplayName == "" {
		agentDisplayName = resolvedAgent.ID
	}
	task.EmitEvent(mgr, protocol.AgentStreamEvent{
		Kind:   protocol.AgentEventStatus,
		Status: "Starting " + agentDisplayName + "…",
	})
	var sessionInitSynced atomic.Bool
	res, err := runner.RunStream(taskCtx, agentcli.StreamRunRequest{
		RunID:           runID,
		Agent:           resolvedAgent,
		Cwd:             realCwd,
		AllowedRoots:    policy.AllowedRoots,
		HomeDir:         s.agent.agentNativeHome,
		Prompt:          msg.Prompt,
		ConversationID:  msg.ConversationID,
		Mode:            msg.Mode,
		Model:           msg.Model,
		ReasoningEffort: msg.ReasoningEffort,
		Attachments:     stagedAttachments,
		OnApproval: func(aCtx context.Context, aprReq protocol.AgentApprovalRequest) (string, string, error) {
			if agentcli.ShouldAutoApproveInteractiveRequest(effectiveMode, msg.ApprovalPolicy, aprReq) {
				dec, optID := agentcli.SelectAutoApproveOption(aprReq)
				return dec, optID, nil
			}
			return task.RequestInteractiveApproval(aCtx, mgr, aprReq)
		},
		OnQuestion: func(qCtx context.Context, qReq protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			return task.RequestInteractiveQuestion(qCtx, mgr, qReq)
		},
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTurnDone {
				evCopy := ev
				turnDoneMu.Lock()
				pendingTurnDone = &evCopy
				turnDoneMu.Unlock()
				return
			}
			if runRevoked.Load() {
				return
			}
			if !s.checkManagedWorkloadPolicyCtx(taskCtx, cancelManagedTask, msg.RequestID, runID, resolvedAgent.ID, realCwd, &runRevoked, true) {
				return
			}
			if ev.Kind == protocol.AgentEventSessionInit && strings.TrimSpace(ev.ConversationID) != "" {
				if !s.isOwnerSession() {
					s.recordGuestConvID(ev.ConversationID)
				}
				s.stopAgentHistoryWatchForConversation(ev.ConversationID)
				sum, changed, notified := task.SetConversationID(mgr, ev.ConversationID)
				if changed || sessionInitSynced.CompareAndSwap(false, true) {
					sessionInitSynced.Store(true)
					s.broadcastOwnerTaskUpdate(task, sum, notified)
				}
			}
			task.EmitEvent(mgr, ev)
		},
	})
	close(stopPolicyWatch)
	<-policyWatchDone

	if err != nil {
		status := protocol.AgentTaskStatusError
		if runRevoked.Load() || errors.Is(err, context.Canceled) {
			status = protocol.AgentTaskStatusCancelled
		}
		task.SetTurnMetrics(msg.ConversationID, cpID, 0)
		task.UpdateStatus(mgr, status, err.Error(), nil)
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:         protocol.AgentEventTurnDone,
			Status:       status,
			CheckpointID: cpID,
			Error:        err.Error(),
		})
		return
	}

	if res.ConversationID != "" && (res.ConfirmedConversationID || (!res.Cancelled && res.ExitCode == 0)) && s.isOwnerSession() {
		historyTitle := agentcli.SanitizeConversationTitle(msg.Prompt, res.ConversationID)
		_, _ = agentcli.RecordHistory(s.agent.effectiveAgentHistoryPath(), protocol.AgentHistoryItem{
			AgentID:        resolvedAgent.ID,
			Cwd:            realCwd,
			ConversationID: res.ConversationID,
			Title:          historyTitle,
			UpdatedAt:      time.Now().UTC().Unix(),
		})
	}

	diffCtx, diffCancel := context.WithTimeout(context.Background(), 6*time.Second)
	diff, _ := agentcli.GitDiffInRoots(diffCtx, realCwd, "", policy.AllowedRoots)
	diffCancel()

	turnDoneMu.Lock()
	finalTurnDone := pendingTurnDone
	turnDoneMu.Unlock()
	if finalTurnDone == nil {
		finalTurnDone = &protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventTurnDone,
			Status: "completed",
		}
	}
	if runRevoked.Load() || res.Cancelled {
		finalTurnDone.Status = "cancelled"
	}
	finalTurnDone.CheckpointID = cpID
	finalTurnDone.ChangedFiles = diff.TotalFiles
	finalTurnDone.Additions = diff.TotalAdditions
	finalTurnDone.Deletions = diff.TotalDeletions
	finalTurnDone.Artifacts = collectTurnOutputArtifacts(mgr, realCwd, cpObj, diff, task.ownerSessionID, task.externalGuest)

	termStatus := protocol.AgentTaskStatusDone
	termErr := ""
	if runRevoked.Load() || res.Cancelled || finalTurnDone.Status == "cancelled" {
		termStatus = protocol.AgentTaskStatusCancelled
	} else if res.ExitCode != 0 {
		termStatus = protocol.AgentTaskStatusError
		termErr = finalTurnDone.Error
	}
	task.SetTurnMetrics(res.ConversationID, cpID, diff.TotalFiles)
	task.UpdateStatus(mgr, termStatus, termErr, nil)
	task.EmitEvent(mgr, *finalTurnDone)
}
