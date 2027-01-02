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

func (t *managedAgentTask) setCrewMetadata(
	crewID, dispatchID, crewRole string,
	onInteractive func(*protocol.AgentApprovalRequest, *protocol.AgentQuestionRequest),
) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.summary.CrewID = crewID
	t.summary.DispatchID = dispatchID
	t.summary.CrewRole = crewRole
	t.onInteractiveChange = onInteractive
	t.mu.Unlock()
}

func (m *agentTaskManager) reactivateCrewTask(parentCtx context.Context, t *managedAgentTask, runID string) (context.Context, error) {
	if m == nil || t == nil {
		return nil, errors.New("task unavailable")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("task manager closed")
	}
	runningCount := 0
	for _, cur := range m.tasks {
		cur.mu.Lock()
		active := isAgentTaskActiveStatus(cur.summary.Status) && !cur.cancelling && cur != t
		cur.mu.Unlock()
		if active {
			runningCount++
		}
	}
	if runningCount >= maxConcurrentAgentTasks {
		m.mu.Unlock()
		return nil, errAgentTaskLimit
	}
	ctx, cancel := context.WithCancel(parentCtx)
	t.mu.Lock()
	if t.cancel != nil {
		t.cancel()
	}
	t.cancel = cancel
	t.cancelling = false
	if strings.TrimSpace(runID) != "" {
		t.summary.RunID = strings.TrimSpace(runID)
	}
	t.summary.Status = protocol.AgentTaskStatusRunning
	t.summary.Error = ""
	t.summary.UpdatedAt = time.Now().UTC().Unix()
	t.mu.Unlock()
	m.mu.Unlock()
	return ctx, nil
}

func (c *managedCrewRun) buildOrchEnv(tokenHex, dispatchID, role string) map[string]string {
	rpcURL, _ := c.mgr.ensureLoopbackServer()
	return map[string]string{
		agentcli.OrchEnvBin:        c.mgr.resolveOrchBinaryPath(),
		agentcli.OrchEnvURL:        rpcURL,
		agentcli.OrchEnvToken:      tokenHex,
		agentcli.OrchEnvCrewID:     c.id,
		agentcli.OrchEnvDispatchID: dispatchID,
		agentcli.OrchEnvRole:       role,
	}
}

func (c *managedCrewRun) spawnCrewGoroutine(fn func()) bool {
	if c == nil || fn == nil {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.wg.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.wg.Done()
		fn()
	}()
	return true
}

func (c *managedCrewRun) launchInitialCoordinatorTurn(stagedAttachments []agentcli.StagedAttachment) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.coordRunning = true
	c.coordTurnSeq = 1
	c.summary.Status = protocol.AgentCrewStatusPlanning
	orchBinHint := preambleOrchBinHint(c.mgr.resolveOrchBinaryPath())
	allowedDesc := make([]protocol.AgentDescriptor, 0, len(c.allowedAgents))
	for _, ag := range c.allowedAgents {
		allowedDesc = append(allowedDesc, protocol.AgentDescriptor{
			ID:             ag.ID,
			Name:           ag.Name,
			Available:      ag.Available,
			SupportsStream: ag.SupportsStream,
			DefaultModel:   ag.DefaultModel,
		})
	}
	prompt := agentcli.BuildCoordinatorPreamble(agentcli.CoordinatorPreambleParams{
		CrewID:          c.id,
		Objective:       c.summary.Objective,
		OrchBin:         orchBinHint,
		WorkspaceCwd:    c.realCwd,
		BaseRef:         c.summary.BaseRef,
		IntegrationPath: c.summary.IntegrationPath,
		MaxParallel:     c.summary.MaxParallel,
		AllowedAgents:   allowedDesc,
	})
	parentCtx := c.ctx
	if c.coordTaskCtx != nil {
		parentCtx = c.coordTaskCtx
	}
	turnCtx, turnCancel := context.WithCancel(parentCtx)
	c.coordCancel = turnCancel
	c.mu.Unlock()

	c.broadcastSnapshot("")
	c.executeCoordinatorTurn(turnCtx, turnCancel, prompt, stagedAttachments, true)
}

func (c *managedCrewRun) prepareCoordinatorWakeTurnLocked() func() {
	if c.closed || isTerminalCrewStatus(c.summary.Status) || c.coordRunning || c.coordTask == nil {
		return nil
	}
	c.stopCoalesceTimerLocked()
	c.coordRunning = true
	c.coordTurnSeq++
	c.pendingWake = false
	reason := firstNonEmptyCrew(c.pendingWakeReason, "worker_events")
	c.pendingWakeReason = ""
	events := append([]string(nil), c.coordEvents...)
	c.coordEvents = nil
	inbox := append([]agentcli.OrchMailItem(nil), c.coordInbox...)
	c.coordInbox = nil
	c.summary.Status = protocol.AgentCrewStatusWakingBrain
	snap := c.snapshotLocked()
	orchBinHint := preambleOrchBinHint(c.mgr.resolveOrchBinaryPath())
	prompt := agentcli.BuildCoordinatorWakeupPrompt(agentcli.CoordinatorWakeupParams{
		CrewID:   c.id,
		Reason:   reason,
		OrchBin:  orchBinHint,
		Events:   events,
		Inbox:    inbox,
		Snapshot: &snap,
	})
	turnCtx, turnCancel := context.WithCancel(c.ctx)
	c.coordCancel = turnCancel
	c.wg.Add(1)

	return func() {
		defer c.wg.Done()
		c.broadcastSnapshot("")
		c.executeCoordinatorTurn(turnCtx, turnCancel, prompt, nil, false)
	}
}

func (c *managedCrewRun) executeCoordinatorTurn(
	turnCtx context.Context,
	turnCancel context.CancelFunc,
	prompt string,
	attachments []agentcli.StagedAttachment,
	isFirstTurn bool,
) {
	defer turnCancel()
	coordTask := c.coordTask
	if coordTask == nil {
		c.mu.Lock()
		c.coordRunning = false
		c.coordCancel = nil
		c.mu.Unlock()
		return
	}
	taskMgr := c.mgr.agent.ensureAgentTaskManager()
	coordTask.mu.Lock()
	runID := coordTask.summary.RunID
	coordTask.mu.Unlock()
	c.mu.Lock()
	activeTaskCtx := c.coordTaskCtx
	turnSeq := c.coordTurnSeq
	c.mu.Unlock()
	if !isFirstTurn {
		runID = fmt.Sprintf("%s-wake-%d", c.id, turnSeq)
		if wakeTaskCtx, rErr := taskMgr.reactivateCrewTask(c.ctx, coordTask, runID); rErr == nil && wakeTaskCtx != nil {
			c.mu.Lock()
			c.coordTaskCtx = wakeTaskCtx
			c.mu.Unlock()
			activeTaskCtx = wakeTaskCtx
		}
	}
	if activeTaskCtx != nil {
		stopTaskLink := context.AfterFunc(activeTaskCtx, turnCancel)
		defer stopTaskLink()
	}

	c.mu.Lock()
	coordAgent := c.coordAgent
	convID := c.summary.ConversationID
	mode := c.coordMode
	model := c.coordModel
	effort := c.coordEffort
	approvalPolicy := c.coordApprovalPolicy
	tok := c.coordToken
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	c.mu.Unlock()

	orchEnv := c.buildOrchEnv(tok, "coordinator", protocol.AgentCrewRoleCoordinator)
	effectiveMode := firstNonEmptyCrew(mode, coordAgent.DefaultMode)

	res, err := c.mgr.runStreamFn(turnCtx, agentcli.StreamRunRequest{
		RunID:           runID,
		Agent:           coordAgent,
		Cwd:             realCwd,
		AllowedRoots:    allowedRoots,
		HomeDir:         c.mgr.agent.agentNativeHome,
		Prompt:          prompt,
		ConversationID:  convID,
		Mode:            mode,
		Model:           model,
		ReasoningEffort: effort,
		Attachments:     attachments,
		OrchEnv:         orchEnv,
		OnApproval: func(aCtx context.Context, aprReq protocol.AgentApprovalRequest) (string, string, error) {
			if agentcli.ShouldAutoApproveInteractiveRequest(effectiveMode, approvalPolicy, aprReq) {
				dec, optID := agentcli.SelectAutoApproveOption(aprReq)
				return dec, optID, nil
			}
			return coordTask.RequestInteractiveApproval(aCtx, taskMgr, aprReq)
		},
		OnQuestion: func(qCtx context.Context, qReq protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			return coordTask.RequestInteractiveQuestion(qCtx, taskMgr, qReq)
		},
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.ConversationID != "" {
				c.mu.Lock()
				if c.summary.ConversationID == "" {
					c.summary.ConversationID = strings.TrimSpace(ev.ConversationID)
				}
				c.mu.Unlock()
			}
			if ev.Kind != protocol.AgentEventTurnDone {
				coordTask.EmitEvent(taskMgr, ev)
			}
		},
	})

	var nextWake func()
	var finalTaskStatus = protocol.AgentTaskStatusDone
	var finalTaskErr string

	c.mu.Lock()
	c.coordRunning = false
	c.coordCancel = nil
	if strings.TrimSpace(res.ConversationID) != "" {
		c.summary.ConversationID = strings.TrimSpace(res.ConversationID)
	}
	taskCancelled := activeTaskCtx != nil && activeTaskCtx.Err() != nil && (c.ctx == nil || c.ctx.Err() == nil)
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		finalTaskStatus = protocol.AgentTaskStatusCancelled
		c.mu.Unlock()
		coordTask.UpdateStatus(taskMgr, finalTaskStatus, "", nil)
		return
	}
	if taskCancelled {
		c.mu.Unlock()
		c.forceCancelInternal("Cancelled by user.", true)
		coordTask.UpdateStatus(taskMgr, protocol.AgentTaskStatusCancelled, "", nil)
		coordTask.EmitEvent(taskMgr, protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventTurnDone,
			Status: "cancelled",
		})
		return
	}

	interruptedForSteer := errors.Is(err, context.Canceled) && c.pendingWake && c.ctx.Err() == nil
	if err != nil && !interruptedForSteer {
		finalTaskStatus = protocol.AgentTaskStatusError
		finalTaskErr = err.Error()
		c.summary.Status = protocol.AgentCrewStatusFailed
		c.summary.Error = clampCrewNote(err.Error())
		c.mu.Unlock()
		coordTask.SetTurnMetrics(c.summary.ConversationID, "", 0)
		coordTask.UpdateStatus(taskMgr, finalTaskStatus, finalTaskErr, nil)
		coordTask.EmitEvent(taskMgr, protocol.AgentStreamEvent{
			Kind:   protocol.AgentEventTurnDone,
			Status: "failed",
			Error:  err.Error(),
		})
		c.broadcastSnapshot("")
		return
	}

	switch {
	case c.finishRequested:
		c.summary.Status = protocol.AgentCrewStatusReadyToApply
	case c.hasOpenGateLocked():
		c.summary.Status = protocol.AgentCrewStatusNeedsYou
	case c.pendingWake:
		nextWake = c.prepareCoordinatorWakeTurnLocked()
	case c.countRunningWorkersLocked() > 0:
		c.summary.Status = protocol.AgentCrewStatusWaitingWorkers
	case len(c.tasks) > 0 && c.allTasksCompletedLocked() && c.summary.MergeClean:
		c.summary.Status = protocol.AgentCrewStatusReadyToApply
	case len(c.tasks) == 0 && len(c.workers) == 0:
		c.summary.Status = protocol.AgentCrewStatusReadyToApply
	default:
		c.summary.Status = protocol.AgentCrewStatusReviewing
	}
	savedConv := c.summary.ConversationID
	c.mu.Unlock()

	coordTask.SetTurnMetrics(savedConv, "", 0)
	coordTask.UpdateStatus(taskMgr, finalTaskStatus, "", nil)
	coordTask.EmitEvent(taskMgr, protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventTurnDone,
		ConversationID: savedConv,
		Status:         "completed",
	})
	c.broadcastSnapshot("")

	if nextWake != nil {
		go nextWake()
	}
}

func (c *managedCrewRun) allTasksCompletedLocked() bool {
	if len(c.tasks) == 0 {
		return false
	}
	for _, tn := range c.tasks {
		if tn.data.Status != protocol.AgentCrewTaskStatusCompleted {
			return false
		}
	}
	return true
}

func (c *managedCrewRun) onWorkerInteractiveStateChanged(
	dispatchID string,
	apr *protocol.AgentApprovalRequest,
	q *protocol.AgentQuestionRequest,
) {
	c.mu.Lock()
	wn, ok := c.workerByID[dispatchID]
	if !ok {
		c.mu.Unlock()
		return
	}
	if apr != nil {
		cp := *apr
		wn.data.PendingApproval = &cp
	} else {
		wn.data.PendingApproval = nil
	}
	if q != nil {
		cp := *q
		wn.data.PendingQuestion = &cp
	} else {
		wn.data.PendingQuestion = nil
	}
	wn.data.UpdatedAt = c.mgr.nowUnix()
	c.recomputeNeedsYouLocked()
	c.mu.Unlock()
	c.broadcastSnapshot("")
}

func (m *agentCrewManager) notifyTaskOrRunCancelled(sum *protocol.AgentTaskSummary, targetID, reason string) {
	if m == nil {
		return
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Cancelled by user."
	}
	trimmedTarget := strings.TrimSpace(targetID)

	if sum != nil && strings.TrimSpace(sum.CrewID) != "" {
		if crew, ok := m.Get(sum.CrewID); ok && crew != nil {
			crew.handleCancelledMemberTask(*sum, trimmedTarget, reason)
			return
		}
	}
	if trimmedTarget == "" {
		return
	}
	m.mu.Lock()
	runs := make([]*managedCrewRun, 0, len(m.crews))
	for _, c := range m.crews {
		runs = append(runs, c)
	}
	m.mu.Unlock()

	for _, crew := range runs {
		if crew != nil && crew.handleCancelledTargetID(trimmedTarget, reason) {
			return
		}
	}
}

func (m *agentCrewManager) cancelActiveCrewsForOwnerSession(sessionID, reason string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Cancelled by user."
	}
	m.mu.Lock()
	runs := make([]*managedCrewRun, 0, len(m.crews))
	for _, c := range m.crews {
		runs = append(runs, c)
	}
	m.mu.Unlock()

	for _, crew := range runs {
		if crew == nil {
			continue
		}
		crew.mu.Lock()
		shouldCancel := !crew.closed && !isTerminalCrewStatus(crew.summary.Status) && crew.ownerSessionID == sessionID
		crew.mu.Unlock()
		if shouldCancel {
			crew.forceCancelInternal(reason, true)
		}
	}
}

func (c *managedCrewRun) handleCancelledMemberTask(sum protocol.AgentTaskSummary, targetID, reason string) {
	if c == nil {
		return
	}
	role := strings.ToLower(strings.TrimSpace(sum.CrewRole))
	dID := strings.TrimSpace(sum.DispatchID)

	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return
	}
	isCoord := role == protocol.AgentCrewRoleCoordinator || strings.EqualFold(dID, protocol.AgentCrewRoleCoordinator)
	if !isCoord && c.coordTask != nil {
		c.coordTask.mu.Lock()
		ctID := strings.TrimSpace(c.coordTask.summary.TaskID)
		crID := strings.TrimSpace(c.coordTask.summary.RunID)
		c.coordTask.mu.Unlock()
		if (sum.TaskID != "" && sum.TaskID == ctID) ||
			(sum.RunID != "" && sum.RunID == crID) ||
			(targetID != "" && (targetID == ctID || targetID == crID)) {
			isCoord = true
		}
	}
	if isCoord {
		c.mu.Unlock()
		c.forceCancelInternal(reason, true)
		return
	}
	if dID != "" {
		wn, ok := c.workerByID[dID]
		alreadyStopped := !ok || wn.stopped
		c.mu.Unlock()
		if !alreadyStopped {
			if _, err := c.stopCrewWorker(dID); err == nil {
				c.broadcastSnapshot("")
			}
		}
		return
	}
	c.mu.Unlock()
	if targetID != "" {
		c.handleCancelledTargetID(targetID, reason)
	}
}

func (c *managedCrewRun) handleCancelledTargetID(targetID, reason string) bool {
	if c == nil || targetID == "" {
		return false
	}
	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return false
	}
	if c.coordTask != nil {
		c.coordTask.mu.Lock()
		ctID := strings.TrimSpace(c.coordTask.summary.TaskID)
		crID := strings.TrimSpace(c.coordTask.summary.RunID)
		c.coordTask.mu.Unlock()
		if targetID == ctID || targetID == crID {
			c.mu.Unlock()
			c.forceCancelInternal(reason, true)
			return true
		}
	}
	var matchedDispatch string
	var alreadyStopped bool
	for _, wn := range c.workers {
		match := strings.TrimSpace(wn.data.BackgroundTaskID) == targetID
		if !match && wn.bgTask != nil {
			wn.bgTask.mu.Lock()
			wtID := strings.TrimSpace(wn.bgTask.summary.TaskID)
			wrID := strings.TrimSpace(wn.bgTask.summary.RunID)
			wn.bgTask.mu.Unlock()
			match = targetID == wtID || targetID == wrID
		}
		if match {
			matchedDispatch = wn.data.DispatchID
			alreadyStopped = wn.stopped
			break
		}
	}
	c.mu.Unlock()

	if matchedDispatch != "" {
		if !alreadyStopped {
			if _, err := c.stopCrewWorker(matchedDispatch); err == nil {
				c.broadcastSnapshot("")
			}
		}
		return true
	}
	return false
}
