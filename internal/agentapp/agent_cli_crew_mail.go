package agentapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (c *managedCrewRun) consumeWorkerFollowUpPromptLocked(wn *crewWorkerNode) string {
	dispatchID := wn.data.DispatchID
	steer := strings.TrimSpace(wn.pendingSteer)
	wn.pendingSteer = ""
	wn.steerInterrupt = false
	wn.queuedFollowUp = false
	items := c.workerInbox[dispatchID]
	delete(c.workerInbox, dispatchID)

	var b strings.Builder
	b.WriteString("[DeskPeer Agent Crew — Follow-Up / Reply]\n")
	if steer != "" {
		fmt.Fprintf(&b, "\nDirect Message:\n%s\n", steer)
	}
	for _, m := range items {
		if strings.TrimSpace(m.Body) != "" && strings.TrimSpace(m.Body) != steer {
			fmt.Fprintf(&b, "\n[%s from %s]:\n%s\n", firstNonEmptyCrew(m.Kind, "mail"), firstNonEmptyCrew(m.From, "coordinator"), strings.TrimSpace(m.Body))
		}
	}
	b.WriteString("\nContinue your assigned task in your worktree and call `orch done` when finished.\n")
	return b.String()
}

func (c *managedCrewRun) deliverCoordinatorSend(to, body string, interrupt bool, sender string) (string, error) {
	target := strings.TrimSpace(to)
	cleanBody := strings.TrimSpace(body)
	if target == "" || cleanBody == "" {
		return "", newCrewErr("invalid_request", "target and message body are required")
	}

	type reopenItem struct {
		wn     *crewWorkerNode
		tn     *crewTaskNode
		prompt string
	}
	var toCancel []context.CancelFunc
	var toReopen []reopenItem
	delivered := 0

	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return "", newCrewErr("crew_closed", "Crew run is no longer active.")
	}
	var matched []*crewWorkerNode
	switch strings.ToLower(target) {
	case "@all":
		for _, wn := range c.workers {
			if wn.data.Lifecycle != protocol.AgentCrewWorkerLifecycleExited {
				matched = append(matched, wn)
			}
		}
	case "@idle":
		for _, wn := range c.workers {
			if wn.data.Lifecycle == protocol.AgentCrewWorkerLifecycleDormant {
				matched = append(matched, wn)
			}
		}
	default:
		wn, ok := c.workerByID[target]
		if !ok {
			c.mu.Unlock()
			return "", newCrewErr("worker_not_found", fmt.Sprintf("worker %q not found", target))
		}
		if wn.data.Lifecycle == protocol.AgentCrewWorkerLifecycleExited {
			c.mu.Unlock()
			return "", newCrewErr("worker_exited", fmt.Sprintf("worker %q has already exited", target))
		}
		matched = []*crewWorkerNode{wn}
	}

	now := c.mgr.nowUnix()
	for _, wn := range matched {
		dID := wn.data.DispatchID
		mail := agentcli.OrchMailItem{
			ID:        "mail-" + protocol.NewID()[:10],
			From:      firstNonEmptyCrew(sender, protocol.AgentCrewRoleCoordinator),
			To:        dID,
			Kind:      "send",
			Body:      cleanBody,
			Interrupt: interrupt,
			CreatedAt: now,
		}
		c.workerInbox[dID] = append(c.workerInbox[dID], mail)
		wn.data.LatestMail = clampCrewNote(cleanBody)
		wn.data.UpdatedAt = now
		delivered++

		switch wn.data.Lifecycle {
		case protocol.AgentCrewWorkerLifecycleRunning:
			if interrupt {
				wn.pendingSteer = cleanBody
				wn.steerInterrupt = true
				if wn.turnCancel != nil {
					toCancel = append(toCancel, wn.turnCancel)
				}
			} else {
				wn.queuedFollowUp = true
			}
		case protocol.AgentCrewWorkerLifecycleDormant:
			if c.countRunningWorkersLocked() < c.summary.MaxParallel {
				wn.stopped = false
				wn.waitingReply = false
				wn.doneReported = false
				wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleRunning
				wn.data.ProgressNote = clampCrewNote("Resumed: " + cleanBody)
				tn := c.taskByID[wn.data.TaskID]
				if tn != nil {
					tn.data.Status = protocol.AgentCrewTaskStatusDispatched
					tn.data.AssignedDispatchID = dID
				}
				prompt := c.consumeWorkerFollowUpPromptLocked(wn)
				c.wg.Add(1)
				toReopen = append(toReopen, reopenItem{wn: wn, tn: tn, prompt: prompt})
			} else {
				wn.queuedFollowUp = true
			}
		}
	}
	c.mu.Unlock()

	for _, fn := range toCancel {
		fn()
	}
	for _, item := range toReopen {
		it := item
		go func() {
			defer c.wg.Done()
			c.executeWorkerLoop(it.wn, it.tn, it.prompt)
		}()
	}
	return fmt.Sprintf("Delivered message to %d worker(s).", delivered), nil
}

func (c *managedCrewRun) deliverCoordinatorReply(replyToID, body string) (string, error) {
	id := strings.Trim(strings.TrimSpace(replyToID), "[]():,\"'")
	cleanBody := strings.TrimSpace(body)
	if id == "" || cleanBody == "" {
		return "", newCrewErr("invalid_request", "reply --id and --body are required")
	}
	c.mu.Lock()
	targetDispatch := ""
	if origin, ok := c.mailLookup[id]; ok {
		targetDispatch = origin.dispatchID
	} else if _, wOK := c.workerByID[id]; wOK {
		targetDispatch = id
	}
	c.mu.Unlock()

	if targetDispatch == "" {
		return "", newCrewErr("mail_not_found", fmt.Sprintf("question or worker %q not found", id))
	}
	if _, err := c.deliverCoordinatorSend(targetDispatch, cleanBody, false, protocol.AgentCrewRoleCoordinator); err != nil {
		return "", err
	}
	return "reply-" + protocol.NewID()[:8], nil
}

func (c *managedCrewRun) deliverUserMessageToCoordinator(prompt string, interrupt bool) error {
	clean := strings.TrimSpace(prompt)
	if clean == "" {
		return newCrewErr("invalid_request", "prompt is required")
	}
	var cancelCoord context.CancelFunc
	var wakeTurn func()

	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return newCrewErr("crew_closed", "Crew run is no longer active.")
	}
	mail := &agentcli.OrchMailItem{
		ID:        "mail-" + protocol.NewID()[:10],
		From:      "user",
		To:        protocol.AgentCrewRoleCoordinator,
		Kind:      "user_steer",
		Body:      clean,
		Interrupt: interrupt,
		CreatedAt: c.mgr.nowUnix(),
	}
	if c.finishRequested {
		c.finishRequested = false
	}
	if c.coordRunning {
		c.coordInbox = append(c.coordInbox, *mail)
		c.coordEvents = append(c.coordEvents, "User message: "+clean)
		c.pendingWake = true
		c.pendingWakeReason = "user_steer"
		if interrupt && c.coordCancel != nil {
			cancelCoord = c.coordCancel
		}
	} else {
		_ = c.enqueueCoordinatorEventLocked(mail, "User message: "+clean, "user_steer", true)
		wakeTurn = c.prepareCoordinatorWakeTurnLocked()
	}
	c.mu.Unlock()

	if cancelCoord != nil {
		cancelCoord()
	}
	if wakeTurn != nil {
		go wakeTurn()
	}
	return nil
}

func (c *managedCrewRun) openUserDecisionGate(question string, options []string, taskID, dispatchID string) protocol.AgentCrewGate {
	c.mu.Lock()
	defer c.mu.Unlock()
	wLabel := ""
	if wn, ok := c.workerByID[strings.TrimSpace(dispatchID)]; ok {
		wLabel = wn.data.Label
		if strings.TrimSpace(taskID) == "" {
			taskID = wn.data.TaskID
		}
	}
	gate := protocol.AgentCrewGate{
		GateID:      "gate-" + protocol.NewID()[:10],
		TaskID:      strings.TrimSpace(taskID),
		DispatchID:  strings.TrimSpace(dispatchID),
		WorkerLabel: wLabel,
		Question:    clampCrewNote(question),
		Options:     dedupNonEmptyStrings(options),
		Status:      protocol.AgentCrewGateStatusOpen,
		CreatedAt:   c.mgr.nowUnix(),
	}
	c.gates = append(c.gates, gate)
	c.summary.Status = protocol.AgentCrewStatusNeedsYou
	c.recomputeNeedsYouLocked()
	return gate
}

func (c *managedCrewRun) resolveUserDecisionGate(gateID, resolution string) error {
	cleanID := strings.TrimSpace(gateID)
	cleanRes := clampCrewNote(resolution)
	var wakeTurn func()

	c.mu.Lock()
	foundIdx := -1
	for i := range c.gates {
		if c.gates[i].GateID == cleanID {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		c.mu.Unlock()
		return newCrewErr("gate_not_found", fmt.Sprintf("gate %q not found", cleanID))
	}
	c.gates[foundIdx].Status = protocol.AgentCrewGateStatusResolved
	c.gates[foundIdx].Resolution = cleanRes
	qText := c.gates[foundIdx].Question
	c.recomputeNeedsYouLocked()

	evLine := fmt.Sprintf("User resolved gate %s (%q) -> %s", cleanID, qText, cleanRes)
	mail := &agentcli.OrchMailItem{
		ID:        "mail-" + protocol.NewID()[:10],
		From:      "user",
		To:        protocol.AgentCrewRoleCoordinator,
		Kind:      "gate_resolved",
		Body:      evLine,
		CreatedAt: c.mgr.nowUnix(),
	}
	if c.enqueueCoordinatorEventLocked(mail, evLine, "gate_resolved", true) {
		wakeTurn = c.prepareCoordinatorWakeTurnLocked()
	}
	c.mu.Unlock()

	if wakeTurn != nil {
		go wakeTurn()
	}
	return nil
}

func (c *managedCrewRun) readWorkerTranscript(dispatchID string, lineLimit int) (protocol.AgentCrewWorker, string, error) {
	c.mu.Lock()
	wn, ok := c.workerByID[strings.TrimSpace(dispatchID)]
	if !ok {
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, "", fmt.Errorf("worker %q not found", dispatchID)
	}
	wCopy := wn.data
	bgTask := wn.bgTask
	c.mu.Unlock()

	if bgTask == nil {
		return wCopy, "", nil
	}
	bgTask.mu.Lock()
	evs := append([]bufferedTaskEvent(nil), bgTask.events...)
	bgTask.mu.Unlock()

	var b strings.Builder
	for _, item := range evs {
		ev := item.event
		switch ev.Kind {
		case protocol.AgentEventTextDelta:
			b.WriteString(ev.Text)
		case protocol.AgentEventToolStart, protocol.AgentEventToolEnd:
			if ev.ToolName != "" || ev.ToolSummary != "" {
				fmt.Fprintf(&b, "\n[tool %s: %s]\n", ev.ToolName, ev.ToolSummary)
			}
		case protocol.AgentEventError:
			if ev.Error != "" {
				fmt.Fprintf(&b, "\n[error: %s]\n", ev.Error)
			}
		}
	}
	full := strings.TrimSpace(b.String())
	if lineLimit > 0 && full != "" {
		lines := strings.Split(full, "\n")
		if len(lines) > lineLimit {
			full = strings.Join(lines[len(lines)-lineLimit:], "\n")
		}
	}
	return wCopy, truncateUTF8String(full, 64*1024), nil
}

func (c *managedCrewRun) stopCrewWorker(dispatchID string) (protocol.AgentCrewWorker, error) {
	c.mu.Lock()
	wn, ok := c.workerByID[strings.TrimSpace(dispatchID)]
	if !ok {
		c.mu.Unlock()
		return protocol.AgentCrewWorker{}, fmt.Errorf("worker %q not found", dispatchID)
	}
	wn.stopped = true
	cancel := wn.turnCancel
	bgTask := wn.bgTask
	ownerSID := c.ownerSessionID
	if wn.data.Lifecycle == protocol.AgentCrewWorkerLifecycleRunning {
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleDormant
	}
	wn.data.PendingApproval = nil
	wn.data.PendingQuestion = nil
	wn.data.ProgressNote = "Stopped."
	wn.data.UpdatedAt = c.mgr.nowUnix()
	if tn, tOK := c.taskByID[wn.data.TaskID]; tOK && tn.data.Status == protocol.AgentCrewTaskStatusDispatched {
		tn.data.Status = protocol.AgentCrewTaskStatusReady
	}
	c.recomputeNeedsYouLocked()
	wCopy := wn.data
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if bgTask != nil && c.mgr.agent != nil {
		_, _ = c.mgr.agent.ensureAgentTaskManager().CancelTask(bgTask.summary.TaskID, ownerSID, false)
	}
	return wCopy, nil
}

func (c *managedCrewRun) toggleCrewWorkerKeepOpen(dispatchID string) (protocol.AgentCrewWorker, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wn, ok := c.workerByID[strings.TrimSpace(dispatchID)]
	if !ok {
		return protocol.AgentCrewWorker{}, fmt.Errorf("worker %q not found", dispatchID)
	}
	wn.data.KeepOpen = !wn.data.KeepOpen
	wn.data.UpdatedAt = c.mgr.nowUnix()
	return wn.data, nil
}

func (c *managedCrewRun) releaseCrewWorker(dispatchID string) (protocol.AgentCrewWorker, error) {
	_, err := c.stopCrewWorker(dispatchID)
	if err != nil {
		return protocol.AgentCrewWorker{}, err
	}
	var removeWT, realCwd string
	var allowedRoots []string
	c.mu.Lock()
	wn := c.workerByID[strings.TrimSpace(dispatchID)]
	wn.data.KeepOpen = false
	wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
	wn.data.UpdatedAt = c.mgr.nowUnix()
	if isTerminalCrewStatus(c.summary.Status) &&
		wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild &&
		strings.TrimSpace(wn.data.WorktreePath) != "" {
		removeWT = wn.data.WorktreePath
		wn.data.WorktreePath = ""
		realCwd = c.realCwd
		allowedRoots = append([]string(nil), c.allowedRoots...)
	}
	wCopy := wn.data
	c.mu.Unlock()

	c.mgr.revokeCrewTokens(c.id, strings.TrimSpace(dispatchID))
	if removeWT != "" {
		rmCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, removeWT, allowedRoots)
		cancel()
	}
	return wCopy, nil
}
