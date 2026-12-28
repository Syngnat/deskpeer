package agentapp

import (
	"context"
	"errors"
	"fmt"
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
	if !s.isExternalGuest() {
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
	tasks := mgr.ListForSession(s.id, s.isExternalGuest())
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
	sum, replay, truncated := t.AttachSubscriber(s.id, msg.SinceSeq, true, s.makeTaskSender())
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskSubscribed,
		RequestID: msg.RequestID,
		TaskID:    sum.TaskID,
		Task:      &sum,
		LastSeq:   sum.LastSeq,
		Truncated: truncated,
	})
	for _, ev := range replay {
		if s.isAgentClosed() {
			return
		}
		evCopy := ev.event
		s.sendAgentMsg(protocol.AgentMessage{
			Type:    protocol.AgentMsgEvent,
			TaskID:  sum.TaskID,
			RunID:   ev.runID,
			AgentID: ev.agent,
			Seq:     ev.seq,
			Replay:  true,
			Event:   &evCopy,
		})
	}
}

func (s *liveSession) handleAgentTaskCancel(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	sum, err := mgr.CancelTask(msg.TaskID, s.id, s.isExternalGuest())
	if err != nil {
		s.sendAgentError(msg.RequestID, msg.TaskID, "", "task_not_found", err.Error())
		return
	}
	s.recordAgentCancelSync(sum.RunID)
}

func (s *liveSession) handleAgentTaskDelete(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	if err := mgr.DeleteTask(msg.TaskID, s.id, s.isExternalGuest()); err != nil {
		s.sendAgentError(msg.RequestID, msg.TaskID, "", "task_not_found", err.Error())
		return
	}
	tasks := mgr.ListForSession(s.id, s.isExternalGuest())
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
	diff, _ := agentcli.GitDiff(diffCtx, realCwd, "")
	diffCancel()

	handoffPrompt := agentcli.BuildHandoffPrompt(srcAgentID, srcTitle, srcSummary, msg.Prompt, diff, srcErr)
	newTaskID := strings.TrimSpace(msg.TaskID)
	if newTaskID == "" {
		newTaskID = protocol.NewID()
	}
	runMsg := protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      msg.RequestID,
		RunID:          newTaskID,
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
		targetAgent.ID,
		targetAgent.Name,
		realCwd,
		"",
		"Handoff -> "+targetAgent.Name,
		msg.Mode,
		msg.ApprovalPolicy,
		s.id,
		s.isExternalGuest(),
	)
	if err != nil {
		code := "task_limit"
		s.sendAgentError(msg.RequestID, newTaskID, targetAgent.ID, code, err.Error())
		return
	}
	sum, _, _ := task.AttachSubscriber(s.id, 0, true, s.makeTaskSender())
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHandoffResult,
		RequestID: msg.RequestID,
		TaskID:    newTaskID,
		RunID:     newTaskID,
		AgentID:   targetAgent.ID,
		Cwd:       realCwd,
		Prompt:    handoffPrompt,
		Task:      &sum,
	})
	go s.executeManagedTaskRun(task, taskCtx, mgr, runMsg, policy, targetAgent, realCwd, nil)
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
	diff, diffErr := agentcli.GitDiff(diffCtx, realCwd, "")
	diffCancel()
	if diffErr != nil && !errors.Is(diffErr, agentcli.ErrNotGitRepo) {
		s.sendAgentError(msg.RequestID, "", reviewer.ID, agentCLIErrorCode(diffErr), diffErr.Error())
		return
	}

	reviewPrompt := agentcli.BuildCrossReviewPrompt(diff, msg.Prompt)
	reviewMode := agentcli.CrossReviewReadOnlyMode(reviewer.Kind)

	reviewCtx, reviewCancel := context.WithTimeout(s.sessionContext(), 3*time.Minute)
	defer reviewCancel()
	runner := agentcli.NewRunner()
	defer runner.Close()

	var textBuf strings.Builder
	var textMu sync.Mutex
	start := time.Now()
	_, runErr := runner.RunStream(reviewCtx, agentcli.StreamRunRequest{
		RunID:        "review-" + protocol.NewID()[:12],
		Agent:        reviewer,
		Cwd:          realCwd,
		AllowedRoots: policy.AllowedRoots,
		Prompt:       reviewPrompt,
		Mode:         reviewMode,
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTextDelta && ev.Text != "" {
				textMu.Lock()
				textBuf.WriteString(ev.Text)
				textMu.Unlock()
			}
		},
	})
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

	effectiveMode := strings.TrimSpace(msg.Mode)
	if effectiveMode == "" {
		effectiveMode = strings.TrimSpace(resolvedAgent.DefaultMode)
	}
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
			if s.isExternalGuest() && ev.Kind == protocol.AgentEventSessionInit && ev.ConversationID != "" {
				s.recordGuestConvID(ev.ConversationID)
			}
			task.EmitEvent(mgr, ev)
		},
	})

	if err != nil {
		status := protocol.AgentTaskStatusError
		if errors.Is(err, context.Canceled) {
			status = protocol.AgentTaskStatusCancelled
		}
		task.UpdateStatus(mgr, status, err.Error(), nil)
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:         protocol.AgentEventTurnDone,
			Status:       status,
			CheckpointID: cpID,
			Error:        err.Error(),
		})
		return
	}

	if res.ConversationID != "" && (res.ConfirmedConversationID || (!res.Cancelled && res.ExitCode == 0)) && !s.isExternalGuest() {
		historyTitle := ""
		reqConvID := strings.TrimSpace(msg.ConversationID)
		if reqConvID == "" || res.ConversationID != reqConvID {
			historyTitle = fmt.Sprintf("%s", truncateTaskTitle(msg.Prompt, 80))
		}
		_, _ = agentcli.RecordHistory(s.agent.effectiveAgentHistoryPath(), protocol.AgentHistoryItem{
			AgentID:        resolvedAgent.ID,
			Cwd:            realCwd,
			ConversationID: res.ConversationID,
			Title:          historyTitle,
			UpdatedAt:      time.Now().UTC().Unix(),
		})
	}

	diffCtx, diffCancel := context.WithTimeout(context.Background(), 6*time.Second)
	diff, _ := agentcli.GitDiff(diffCtx, realCwd, "")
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
	finalTurnDone.CheckpointID = cpID
	finalTurnDone.ChangedFiles = diff.TotalFiles
	finalTurnDone.Additions = diff.TotalAdditions
	finalTurnDone.Deletions = diff.TotalDeletions
	finalTurnDone.Artifacts = collectTurnOutputArtifacts(mgr, realCwd, cpObj, diff, task.ownerSessionID, task.externalGuest)
	task.EmitEvent(mgr, *finalTurnDone)
	if res.Cancelled {
		finalTurnDone.Status = "cancelled"
		task.UpdateStatus(mgr, protocol.AgentTaskStatusCancelled, "", nil)
	} else if res.ExitCode != 0 {
		task.UpdateStatus(mgr, protocol.AgentTaskStatusError, finalTurnDone.Error, nil)
	} else {
		task.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	}
}
