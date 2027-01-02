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

type crewDispatchSpec struct {
	TaskID       string
	AgentID      string
	Model        string
	WorktreeMode string
	Label        string
	Role         string
	KeepOpen     bool
	RetryOf      string
}

type crewCodedError struct {
	code string
	msg  string
}

func (e crewCodedError) Error() string { return e.msg }

func newCrewErr(code, msg string) error {
	return crewCodedError{code: code, msg: msg}
}

func crewErrCode(err error, fallback string) string {
	var ce crewCodedError
	if errors.As(err, &ce) && ce.code != "" {
		return ce.code
	}
	return fallback
}

func (c *managedCrewRun) startWorkerForTask(ctx context.Context, spec crewDispatchSpec) (protocol.AgentCrewWorker, error) {
	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, newCrewErr("crew_closed", "Crew run is no longer active.")
	}
	tn, ok := c.taskByID[strings.TrimSpace(spec.TaskID)]
	if !ok {
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, newCrewErr("task_not_found", fmt.Sprintf("task %q not found", spec.TaskID))
	}
	if strings.TrimSpace(spec.RetryOf) != "" {
		if prev, pOK := c.workerByID[strings.TrimSpace(spec.RetryOf)]; pOK && prev.data.TaskID == tn.data.TaskID && !prev.doneReported {
			c.recordTaskFailureLocked(tn, prev, "prior attempt retried via --retry-of")
		}
	}
	if tn.data.CircuitBroken || tn.data.FailureCount >= maxCrewTaskFailures {
		tn.data.CircuitBroken = true
		tn.data.Status = protocol.AgentCrewTaskStatusFailed
		c.recomputeTaskReadinessLocked()
		c.mu.Unlock()
		c.broadcastSnapshot("")
		return protocol.AgentCrewWorker{}, newCrewErr(
			"circuit_broken",
			fmt.Sprintf("task %q circuit breaker tripped after %d failed attempts", tn.data.TaskID, tn.data.FailureCount),
		)
	}
	c.recomputeTaskReadinessLocked()
	if tn.data.Status == protocol.AgentCrewTaskStatusDispatched {
		if curW, wOK := c.workerByID[tn.data.AssignedDispatchID]; wOK && curW.data.Lifecycle == protocol.AgentCrewWorkerLifecycleRunning {
			c.mu.Unlock()
			return protocol.AgentCrewWorker{}, newCrewErr("task_already_running", fmt.Sprintf("task %q already has running worker %s", tn.data.TaskID, curW.data.DispatchID))
		}
	}
	if tn.data.Status == protocol.AgentCrewTaskStatusPending || tn.data.Status == protocol.AgentCrewTaskStatusBlocked {
		st := tn.data.Status
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, newCrewErr("deps_not_ready", fmt.Sprintf("task %q is %s (dependencies not yet completed)", tn.data.TaskID, st))
	}
	if c.countRunningWorkersLocked() >= c.summary.MaxParallel {
		maxP := c.summary.MaxParallel
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, newCrewErr("max_parallel_reached", fmt.Sprintf("Crew max_parallel (%d) active workers reached", maxP))
	}
	chosenAgent, aErr := c.selectWorkerAgentLocked(spec.AgentID, tn.data.AgentID)
	if aErr != nil {
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, newCrewErr("agent_not_allowed", aErr.Error())
	}

	c.nextWorkerSeq++
	dispatchID := fmt.Sprintf("w%d", c.nextWorkerSeq)
	role := firstNonEmptyCrew(spec.Role, tn.data.Role, protocol.AgentCrewRoleWorker)
	label := firstNonEmptyCrew(spec.Label, tn.data.Title, dispatchID)
	wtMode := strings.ToLower(strings.TrimSpace(spec.WorktreeMode))
	if wtMode == "" {
		wtMode = protocol.AgentCrewWorktreeNewChild
	}
	model := strings.TrimSpace(spec.Model)
	priorAttempts := tn.data.FailureCount
	depContext := c.dependencyContextLocked(tn)
	taskTitle := tn.data.Title
	taskSpec := tn.data.Spec
	realCwd := c.realCwd
	baseRef := c.summary.BaseRef
	allowedRoots := append([]string(nil), c.allowedRoots...)
	mode := c.coordMode
	approvalPolicy := c.coordApprovalPolicy
	ownerSID := c.ownerSessionID
	now := c.mgr.nowUnix()

	wn := &crewWorkerNode{
		data: protocol.AgentCrewWorker{
			DispatchID:   dispatchID,
			TaskID:       tn.data.TaskID,
			Label:        label,
			Role:         role,
			AgentID:      chosenAgent.ID,
			AgentName:    chosenAgent.Name,
			Model:        firstNonEmptyCrew(model, chosenAgent.DefaultModel),
			WorktreeMode: wtMode,
			Lifecycle:    protocol.AgentCrewWorkerLifecycleRunning,
			KeepOpen:     spec.KeepOpen,
			ProgressNote: "Provisioning workspace...",
			StartedAt:    now,
			UpdatedAt:    now,
		},
		agent: chosenAgent,
	}
	c.workers = append(c.workers, wn)
	c.workerByID[dispatchID] = wn
	tn.data.Status = protocol.AgentCrewTaskStatusDispatched
	tn.data.AssignedDispatchID = dispatchID
	tn.data.AgentID = chosenAgent.ID
	c.mu.Unlock()

	rollbackStart := func(code, errMsg, createdChildWT string) (protocol.AgentCrewWorker, error) {
		if createdChildWT != "" {
			rmCtx, rmCancel := context.WithTimeout(context.Background(), 8*time.Second)
			_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, createdChildWT, allowedRoots)
			rmCancel()
		}
		c.mu.Lock()
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
		wn.data.Outcome = protocol.AgentCrewOutcomeFailed
		wn.data.Error = clampCrewNote(errMsg)
		c.recordTaskFailureLocked(tn, wn, errMsg)
		c.mu.Unlock()
		c.broadcastSnapshot("")
		return protocol.AgentCrewWorker{}, newCrewErr(code, errMsg)
	}

	var wtPath, wtBranch, runCwd, createdChildWT string
	wtCtx, wtCancel := context.WithTimeout(ctx, 20*time.Second)
	switch wtMode {
	case protocol.AgentCrewWorktreeNewChild:
		info, subCwd, wtErr := agentcli.CreateNamedTaskWorktreeInRoots(wtCtx, realCwd, chosenAgent.ID, tn.data.TaskID+"-"+dispatchID, baseRef, allowedRoots)
		wtCancel()
		if wtErr != nil {
			code := "worktree_error"
			if errors.Is(wtErr, agentcli.ErrNotGitRepo) {
				code = "not_git_repo"
			}
			return rollbackStart(code, wtErr.Error(), "")
		}
		wtPath, wtBranch, runCwd, createdChildWT = info.Path, info.Branch, subCwd, info.Path
	case protocol.AgentCrewWorktreeIntegration:
		intPath, intBranch, subCwd, wtErr := c.ensureIntegrationWorktree(wtCtx)
		wtCancel()
		if wtErr != nil {
			return rollbackStart("worktree_error", wtErr.Error(), "")
		}
		wtPath, wtBranch, runCwd = intPath, intBranch, subCwd
	default:
		wtCancel()
		wtPath, runCwd = realCwd, realCwd
	}

	tokHex, tokErr := c.mgr.mintCapabilityToken(c.id, protocol.AgentCrewRoleWorker, tn.data.TaskID, dispatchID)
	if tokErr != nil {
		return rollbackStart("internal_error", tokErr.Error(), createdChildWT)
	}

	bgTaskID := fmt.Sprintf("%s-%s", c.id, dispatchID)
	taskMgr := c.mgr.agent.ensureAgentTaskManager()
	bgTask, bgTaskCtx, tErr := taskMgr.CreateTask(
		c.ctx,
		bgTaskID,
		bgTaskID,
		chosenAgent.ID,
		chosenAgent.Name,
		runCwd,
		"",
		fmt.Sprintf("[Crew %s] %s", label, taskTitle),
		mode,
		approvalPolicy,
		ownerSID,
		false,
	)
	if tErr != nil {
		c.mgr.revokeCrewTokens(c.id, dispatchID)
		return rollbackStart("task_limit", tErr.Error(), createdChildWT)
	}
	bgTask.setCrewMetadata(c.id, dispatchID, role, func(apr *protocol.AgentApprovalRequest, q *protocol.AgentQuestionRequest) {
		c.onWorkerInteractiveStateChanged(dispatchID, apr, q)
	})

	orchBinHint := preambleOrchBinHint(c.mgr.resolveOrchBinaryPath())
	initialPrompt := agentcli.BuildWorkerDispatchPreamble(agentcli.WorkerDispatchPreambleParams{
		CrewID:            c.id,
		DispatchID:        dispatchID,
		TaskID:            tn.data.TaskID,
		Label:             label,
		Role:              role,
		Title:             taskTitle,
		Spec:              taskSpec,
		OrchBin:           orchBinHint,
		WorktreeMode:      wtMode,
		WorktreePath:      wtPath,
		Branch:            wtBranch,
		KeepOpen:          spec.KeepOpen,
		PriorAttempts:     priorAttempts,
		DependencyContext: depContext,
	})

	if hook := c.testAfterWorkerBgTaskCreated; hook != nil {
		hook()
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		c.mgr.revokeCrewTokens(c.id, dispatchID)
		_, _ = taskMgr.CancelTask(bgTaskID, ownerSID, false)
		bgTask.UpdateStatus(taskMgr, protocol.AgentTaskStatusCancelled, "Crew run closed while starting worker.", nil)
		return rollbackStart("crew_closed", "Crew run closed while starting worker.", createdChildWT)
	}
	wn.runCwd = runCwd
	wn.tokenHex = tokHex
	wn.bgTask = bgTask
	wn.taskCtx = bgTaskCtx
	wn.data.BackgroundTaskID = bgTaskID
	wn.data.WorktreePath = wtPath
	wn.data.Branch = wtBranch
	wn.data.ProgressNote = "Running..."
	wn.data.UpdatedAt = c.mgr.nowUnix()
	outSnap := wn.data
	c.wg.Add(1)
	c.mu.Unlock()

	c.broadcastSnapshot("")
	go func() {
		defer c.wg.Done()
		c.executeWorkerLoop(wn, tn, initialPrompt)
	}()
	return outSnap, nil
}

func (c *managedCrewRun) executeWorkerLoop(wn *crewWorkerNode, tn *crewTaskNode, firstPrompt string) {
	taskMgr := c.mgr.agent.ensureAgentTaskManager()
	prompt := firstPrompt
	turnIdx := 0

	for {
		turnIdx++
		c.mu.Lock()
		if c.closed || wn.stopped {
			wn.turnCancel = nil
			c.mu.Unlock()
			return
		}
		wn.turnSeq++
		turnSeq := wn.turnSeq
		dispatchID := wn.data.DispatchID
		bgTask := wn.bgTask
		c.mu.Unlock()

		runID := fmt.Sprintf("%s-%s-t%d", c.id, dispatchID, turnSeq)
		if turnSeq > 1 && bgTask != nil {
			if wakeTaskCtx, rErr := taskMgr.reactivateCrewTask(c.ctx, bgTask, runID); rErr == nil && wakeTaskCtx != nil {
				c.mu.Lock()
				wn.taskCtx = wakeTaskCtx
				c.mu.Unlock()
			}
		}

		c.mu.Lock()
		if c.closed || wn.stopped {
			wn.turnCancel = nil
			c.mu.Unlock()
			return
		}
		if wn.steerInterrupt && (wn.pendingSteer != "" || len(c.workerInbox[wn.data.DispatchID]) > 0) {
			followUp := c.consumeWorkerFollowUpPromptLocked(wn)
			if turnIdx == 1 {
				prompt = strings.TrimSpace(prompt) + "\n\n" + followUp
			} else {
				prompt = followUp
			}
		}
		activeTaskCtx := wn.taskCtx
		parentCtx := c.ctx
		if activeTaskCtx != nil {
			parentCtx = activeTaskCtx
		}
		turnCtx, turnCancel := context.WithCancel(parentCtx)
		wn.turnCancel = turnCancel
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleRunning
		convID := wn.conversationID
		runCwd := wn.runCwd
		ag := wn.agent
		tok := wn.tokenHex
		model := wn.data.Model
		mode := c.coordMode
		effort := c.coordEffort
		approvalPolicy := c.coordApprovalPolicy
		allowedRoots := append([]string(nil), c.allowedRoots...)
		c.mu.Unlock()

		orchEnv := c.buildOrchEnv(tok, dispatchID, protocol.AgentCrewRoleWorker)
		effectiveMode := firstNonEmptyCrew(mode, ag.DefaultMode)

		res, err := c.mgr.runStreamFn(turnCtx, agentcli.StreamRunRequest{
			RunID:           runID,
			Agent:           ag,
			Cwd:             runCwd,
			AllowedRoots:    allowedRoots,
			HomeDir:         c.mgr.agent.agentNativeHome,
			Prompt:          prompt,
			ConversationID:  convID,
			Mode:            mode,
			Model:           model,
			ReasoningEffort: effort,
			OrchEnv:         orchEnv,
			OnApproval: func(aCtx context.Context, aprReq protocol.AgentApprovalRequest) (string, string, error) {
				if agentcli.ShouldAutoApproveInteractiveRequest(effectiveMode, approvalPolicy, aprReq) {
					dec, optID := agentcli.SelectAutoApproveOption(aprReq)
					return dec, optID, nil
				}
				return bgTask.RequestInteractiveApproval(aCtx, taskMgr, aprReq)
			},
			OnQuestion: func(qCtx context.Context, qReq protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
				return bgTask.RequestInteractiveQuestion(qCtx, taskMgr, qReq)
			},
			OnEvent: func(ev protocol.AgentStreamEvent) {
				if ev.ConversationID != "" {
					c.mu.Lock()
					if wn.conversationID == "" {
						wn.conversationID = strings.TrimSpace(ev.ConversationID)
					}
					c.mu.Unlock()
				}
				if ev.Kind != protocol.AgentEventTurnDone && bgTask != nil {
					bgTask.EmitEvent(taskMgr, ev)
				}
			},
		})
		turnCancel()

		c.mu.Lock()
		skipDiff := c.closed || wn.stopped || (c.ctx != nil && c.ctx.Err() != nil) || (activeTaskCtx != nil && activeTaskCtx.Err() != nil)
		c.mu.Unlock()
		var files, add, del int
		if !skipDiff {
			files, add, del = c.computeWorkerDiffStats(wn)
		}
		var wakeTurn func()
		var bgTermStatus = protocol.AgentTaskStatusDone
		var bgTermErr string

		c.mu.Lock()
		wn.turnCancel = nil
		if strings.TrimSpace(res.ConversationID) != "" {
			wn.conversationID = strings.TrimSpace(res.ConversationID)
		}
		if files > 0 || add > 0 || del > 0 {
			wn.data.ChangedFiles, wn.data.Additions, wn.data.Deletions = files, add, del
		}
		wn.data.UpdatedAt = c.mgr.nowUnix()

		directTaskCancelled := false
		if !c.closed && !wn.stopped && activeTaskCtx != nil && activeTaskCtx.Err() != nil && (c.ctx == nil || c.ctx.Err() == nil) {
			directTaskCancelled = true
			wn.stopped = true
			if wn.data.Lifecycle == protocol.AgentCrewWorkerLifecycleRunning {
				wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleDormant
			}
			wn.data.PendingApproval = nil
			wn.data.PendingQuestion = nil
			wn.data.ProgressNote = "Stopped."
			if tn != nil && tn.data.Status == protocol.AgentCrewTaskStatusDispatched {
				tn.data.Status = protocol.AgentCrewTaskStatusReady
			}
			c.recomputeNeedsYouLocked()
			if c.countRunningWorkersLocked() == 0 {
				taskID := wn.data.TaskID
				if tn != nil {
					taskID = tn.data.TaskID
				}
				evLine := fmt.Sprintf("Worker %s (%s) on task %s was stopped.", dispatchID, wn.data.Label, taskID)
				mail := &agentcli.OrchMailItem{
					ID:        "mail-" + protocol.NewID()[:10],
					From:      dispatchID,
					To:        protocol.AgentCrewRoleCoordinator,
					Kind:      "worker_stopped",
					Body:      evLine,
					CreatedAt: c.mgr.nowUnix(),
				}
				if c.enqueueCoordinatorEventLocked(mail, evLine, "worker_stopped", false) {
					wakeTurn = c.prepareCoordinatorWakeTurnLocked()
				}
			}
		}

		if c.closed || wn.stopped {
			bgTermStatus = protocol.AgentTaskStatusCancelled
			if wakeTurn == nil && c.pendingWake && !c.coordRunning && !c.hasOpenGateLocked() && c.countRunningWorkersLocked() == 0 {
				wakeTurn = c.prepareCoordinatorWakeTurnLocked()
			}
			c.mu.Unlock()
			if directTaskCancelled {
				c.mgr.revokeCrewTokens(c.id, dispatchID)
			}
			if bgTask != nil {
				bgTask.UpdateStatus(taskMgr, bgTermStatus, "", nil)
			}
			c.broadcastSnapshot("")
			if wakeTurn != nil {
				go wakeTurn()
			}
			return
		}

		if wn.pendingSteer != "" || (wn.queuedFollowUp && len(c.workerInbox[dispatchID]) > 0) {
			prompt = c.consumeWorkerFollowUpPromptLocked(wn)
			c.mu.Unlock()
			c.broadcastSnapshot("")
			continue
		}

		if wn.doneReported || wn.waitingReply {
			wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleDormant
			if c.pendingWake && !c.coordRunning && !c.hasOpenGateLocked() && c.countRunningWorkersLocked() == 0 {
				wakeTurn = c.prepareCoordinatorWakeTurnLocked()
			}
			savedConv := wn.conversationID
			c.mu.Unlock()
			if bgTask != nil {
				bgTask.SetTurnMetrics(savedConv, "", files)
				bgTask.UpdateStatus(taskMgr, protocol.AgentTaskStatusDone, "", nil)
				bgTask.EmitEvent(taskMgr, protocol.AgentStreamEvent{
					Kind:           protocol.AgentEventTurnDone,
					ConversationID: savedConv,
					Status:         "completed",
					ChangedFiles:   files,
					Additions:      add,
					Deletions:      del,
				})
			}
			c.broadcastSnapshot("")
			if wakeTurn != nil {
				go wakeTurn()
			}
			return
		}

		exitDetail := "worker process exited without calling orch done"
		if err != nil {
			exitDetail = err.Error()
		} else if res.ExitCode != 0 {
			exitDetail = fmt.Sprintf("worker exited with code %d without calling orch done", res.ExitCode)
		}
		bgTermStatus = protocol.AgentTaskStatusError
		bgTermErr = exitDetail
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
		wn.data.Outcome = protocol.AgentCrewOutcomeFailed
		wn.data.Error = clampCrewNote(exitDetail)
		c.recordTaskFailureLocked(tn, wn, exitDetail)
		evLine := fmt.Sprintf(
			"escalation: exited — Worker %s (%s) on task %s exited without calling orch done (failures=%d, circuit_broken=%t): %s",
			dispatchID, wn.data.Label, tn.data.TaskID, tn.data.FailureCount, tn.data.CircuitBroken, exitDetail,
		)
		mail := &agentcli.OrchMailItem{
			ID:        "mail-" + protocol.NewID()[:10],
			From:      dispatchID,
			To:        protocol.AgentCrewRoleCoordinator,
			Kind:      "escalation: exited",
			Body:      evLine,
			CreatedAt: c.mgr.nowUnix(),
		}
		if c.enqueueCoordinatorEventLocked(mail, evLine, "escalation: exited", false) {
			wakeTurn = c.prepareCoordinatorWakeTurnLocked()
		}
		savedConv := wn.conversationID
		c.mu.Unlock()

		if bgTask != nil {
			bgTask.SetTurnMetrics(savedConv, "", files)
			bgTask.UpdateStatus(taskMgr, bgTermStatus, bgTermErr, nil)
			bgTask.EmitEvent(taskMgr, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: savedConv,
				Status:         "failed",
				Error:          bgTermErr,
			})
		}
		c.broadcastSnapshot("")
		if wakeTurn != nil {
			go wakeTurn()
		}
		return
	}
}
