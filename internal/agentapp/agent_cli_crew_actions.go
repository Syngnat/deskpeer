package agentapp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (c *managedCrewRun) handleOrchFanout(ctx context.Context, req agentcli.OrchRPCRequest) (agentcli.OrchRPCResponse, int) {
	var specs []crewDispatchSpec
	var createdTasks []protocol.AgentCrewTask

	c.mu.Lock()
	if len(req.Plan) > 0 {
		planNodes := make([]*crewTaskNode, 0, len(req.Plan))
		for _, item := range req.Plan {
			title := firstNonEmptyCrew(item.Title, item.Label, item.TaskID)
			node, err := c.createOrUpsertTaskLocked(
				item.TaskID,
				title,
				item.Spec,
				item.Deps,
				firstNonEmptyCrew(item.AgentID, req.AgentID),
				item.Role,
			)
			if err != nil {
				c.mu.Unlock()
				return agentcli.OrchRPCResponse{OK: false, Action: agentcli.OrchActionFanout, ErrorCode: "invalid_dag", Error: err.Error()}, http.StatusBadRequest
			}
			planNodes = append(planNodes, node)
		}
		if err := c.validateDAGAndRecomputeLocked(); err != nil {
			c.mu.Unlock()
			return agentcli.OrchRPCResponse{OK: false, Action: agentcli.OrchActionFanout, ErrorCode: "invalid_dag", Error: err.Error()}, http.StatusBadRequest
		}
		freeSlots := c.summary.MaxParallel - c.countRunningWorkersLocked()
		for i, node := range planNodes {
			tCopy := node.data
			tCopy.Deps = append([]string(nil), node.data.Deps...)
			createdTasks = append(createdTasks, tCopy)
			if node.data.Status == protocol.AgentCrewTaskStatusReady && len(specs) < freeSlots {
				item := req.Plan[i]
				specs = append(specs, crewDispatchSpec{
					TaskID:       node.data.TaskID,
					AgentID:      firstNonEmptyCrew(item.AgentID, req.AgentID),
					Model:        firstNonEmptyCrew(item.Model, req.Model),
					WorktreeMode: firstNonEmptyCrew(item.WorktreeMode, req.WorktreeMode, protocol.AgentCrewWorktreeNewChild),
					Label:        firstNonEmptyCrew(item.Label, node.data.Title),
					Role:         item.Role,
					KeepOpen:     item.KeepOpen || req.KeepOpen,
				})
			}
		}
	} else {
		c.recomputeTaskReadinessLocked()
		freeSlots := c.summary.MaxParallel - c.countRunningWorkersLocked()
		for _, tid := range req.TaskIDs {
			node, ok := c.taskByID[strings.TrimSpace(tid)]
			if !ok {
				c.mu.Unlock()
				return agentcli.OrchRPCResponse{OK: false, Action: agentcli.OrchActionFanout, ErrorCode: "task_not_found", Error: fmt.Sprintf("task %q not found", tid)}, http.StatusNotFound
			}
			createdTasks = append(createdTasks, node.data)
			if node.data.Status == protocol.AgentCrewTaskStatusReady && len(specs) < freeSlots {
				specs = append(specs, crewDispatchSpec{
					TaskID:       node.data.TaskID,
					AgentID:      req.AgentID,
					Model:        req.Model,
					WorktreeMode: firstNonEmptyCrew(req.WorktreeMode, protocol.AgentCrewWorktreeNewChild),
					Label:        node.data.Title,
					KeepOpen:     req.KeepOpen,
				})
			}
		}
	}
	c.mu.Unlock()

	type launchRes struct {
		idx int
		wk  protocol.AgentCrewWorker
		err error
	}
	results := make([]launchRes, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, spec crewDispatchSpec) {
			defer wg.Done()
			wk, err := c.startWorkerForTask(ctx, spec)
			results[idx] = launchRes{idx: idx, wk: wk, err: err}
		}(i, sp)
	}
	wg.Wait()

	var launched []protocol.AgentCrewWorker
	var errs []string
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err.Error())
		} else {
			launched = append(launched, r.wk)
		}
	}
	if len(specs) > 0 && len(launched) == 0 && len(errs) > 0 {
		return agentcli.OrchRPCResponse{
			OK: false, Action: agentcli.OrchActionFanout,
			ErrorCode: "fanout_failed", Error: strings.Join(errs, "; "),
		}, http.StatusBadRequest
	}
	snap := c.broadcastSnapshot("")
	msg := fmt.Sprintf("Fanned out %d concurrent worker(s) (%d DAG task(s) registered). End your turn now.", len(launched), len(createdTasks))
	if len(errs) > 0 {
		msg += " Partial errors: " + strings.Join(errs, "; ")
	}
	return agentcli.OrchRPCResponse{
		OK:      true,
		Action:  agentcli.OrchActionFanout,
		Message: msg,
		Tasks:   createdTasks,
		Workers: launched,
		Crew:    &snap,
	}, http.StatusOK
}

func (c *managedCrewRun) handleWorkerOrchDone(tok crewCapabilityToken, req agentcli.OrchRPCRequest) (agentcli.OrchRPCResponse, int) {
	normOutcome := strings.ToLower(strings.TrimSpace(req.Outcome))
	if normOutcome == "" {
		normOutcome = protocol.AgentCrewOutcomeSucceeded
	}
	if normOutcome != protocol.AgentCrewOutcomeSucceeded && normOutcome != protocol.AgentCrewOutcomeFailed {
		return agentcli.OrchRPCResponse{
			OK: false, Action: agentcli.OrchActionDone, ErrorCode: "invalid_outcome",
			Error: "outcome must be succeeded or failed",
		}, http.StatusBadRequest
	}

	c.mu.Lock()
	wn, ok := c.workerByID[tok.dispatchID]
	tn, tOK := c.taskByID[tok.taskID]
	if !ok || !tOK || wn.data.TaskID != tok.taskID {
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{
			OK: false, Action: agentcli.OrchActionDone, ErrorCode: "forbidden",
			Error: "worker task_id/dispatch_id verification failed",
		}, http.StatusForbidden
	}
	c.mu.Unlock()

	files, add, del := c.computeWorkerDiffStats(wn)
	var wakeTurn func()

	c.mu.Lock()
	now := c.mgr.nowUnix()
	summary := clampCrewNote(firstNonEmptyCrew(req.Summary, normOutcome))
	wn.doneReported = true
	wn.waitingReply = false
	wn.data.Outcome = normOutcome
	wn.data.ChangedFiles = files
	wn.data.Additions = add
	wn.data.Deletions = del
	wn.data.ProgressNote = summary
	wn.data.LatestMail = summary
	wn.data.UpdatedAt = now

	if normOutcome == protocol.AgentCrewOutcomeSucceeded {
		tn.everCompleted = true
		tn.data.Status = protocol.AgentCrewTaskStatusCompleted
		tn.data.Result = summary
		tn.data.ProgressNote = summary
		c.recomputeTaskReadinessLocked()
	} else {
		wn.data.Error = summary
		c.recordTaskFailureLocked(tn, wn, summary)
	}

	evLine := fmt.Sprintf(
		"Worker %s (%s) finished task %s: outcome=%s diff=%d files (+%d/-%d) summary=%s",
		tok.dispatchID, wn.data.Label, tok.taskID, normOutcome, files, add, del, summary,
	)
	mailID := "mail-" + protocol.NewID()[:10]
	c.mailLookup[mailID] = crewMailOrigin{dispatchID: tok.dispatchID, taskID: tok.taskID, kind: "done"}
	mail := &agentcli.OrchMailItem{
		ID:        mailID,
		From:      tok.dispatchID,
		To:        protocol.AgentCrewRoleCoordinator,
		Kind:      "done",
		Body:      evLine,
		CreatedAt: now,
	}
	if c.enqueueCoordinatorEventLocked(mail, evLine, "worker_done", false) {
		wakeTurn = c.prepareCoordinatorWakeTurnLocked()
	}
	wCopy := wn.data
	tCopy := tn.data
	c.mu.Unlock()

	snap := c.broadcastSnapshot("")
	if wakeTurn != nil {
		go wakeTurn()
	}
	return agentcli.OrchRPCResponse{
		OK:      true,
		Action:  agentcli.OrchActionDone,
		Message: "Completion recorded.",
		Worker:  &wCopy,
		Task:    &tCopy,
		Crew:    &snap,
	}, http.StatusOK
}

func (c *managedCrewRun) handleOrchFinish(ctx context.Context, req agentcli.OrchRPCRequest) (agentcli.OrchRPCResponse, int) {
	c.mu.Lock()
	needAutoMerge := strings.TrimSpace(c.summary.IntegrationPath) == ""
	hasChildWT := false
	for _, wn := range c.workers {
		if wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild && strings.TrimSpace(wn.data.WorktreePath) != "" {
			hasChildWT = true
			break
		}
	}
	c.mu.Unlock()

	mCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if needAutoMerge && hasChildWT {
		rep, err := c.runCrewIntegrationMerge(mCtx, nil)
		if err != nil {
			return agentcli.OrchRPCResponse{OK: false, Action: agentcli.OrchActionFinish, ErrorCode: "merge_failed", Error: err.Error()}, http.StatusBadRequest
		}
		if !rep.Clean {
			return agentcli.OrchRPCResponse{
				OK: false, Action: agentcli.OrchActionFinish, ErrorCode: "merge_conflict",
				Error: fmt.Sprintf("cannot finish while integration worktree has conflicts: %s", strings.Join(rep.ConflictFiles, ", ")),
				MergeReport: &rep,
			}, http.StatusConflict
		}
	} else {
		c.refreshIntegrationStatsIfPresent(mCtx)
	}

	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return agentcli.OrchRPCResponse{
			OK: false, Action: agentcli.OrchActionFinish, ErrorCode: "crew_closed",
			Error: "Crew run is no longer active.",
		}, http.StatusConflict
	}
	c.finishRequested = true
	c.summary.Status = protocol.AgentCrewStatusReadyToApply
	c.summary.StatusNote = clampCrewNote(req.Summary)
	if len(c.summary.ConflictFiles) == 0 {
		c.summary.MergeClean = true
	}
	c.mu.Unlock()

	snap := c.broadcastSnapshot("")
	return agentcli.OrchRPCResponse{
		OK:      true,
		Action:  agentcli.OrchActionFinish,
		Message: "Crew pre-integration ready for user review & apply.",
		Crew:    &snap,
	}, http.StatusOK
}
