package agentapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

func (c *managedCrewRun) collectCandidateWorkerWorktreesLocked(explicit []string) ([]string, error) {
	if len(explicit) > 0 {
		out := make([]string, 0, len(explicit))
		for _, tok := range explicit {
			trimmed := strings.TrimSpace(tok)
			if trimmed == "" {
				continue
			}
			if wn, ok := c.workerByID[trimmed]; ok {
				if strings.TrimSpace(wn.data.WorktreePath) != "" && wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild {
					out = append(out, wn.data.WorktreePath)
				}
				continue
			}
			out = append(out, trimmed)
		}
		return dedupNonEmptyStrings(out), nil
	}

	var out []string
	// Prefer assigned workers of completed tasks in DAG task order so superseded
	// failed retry worktrees are never accidentally merged.
	assignedUsed := make(map[string]struct{})
	for _, tn := range c.tasks {
		if tn.data.Status != protocol.AgentCrewTaskStatusCompleted {
			continue
		}
		if wn, ok := c.workerByID[tn.data.AssignedDispatchID]; ok {
			if wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild && strings.TrimSpace(wn.data.WorktreePath) != "" {
				out = append(out, wn.data.WorktreePath)
				assignedUsed[wn.data.DispatchID] = struct{}{}
			}
		}
	}
	for _, wn := range c.workers {
		if _, already := assignedUsed[wn.data.DispatchID]; already {
			continue
		}
		if wn.data.Outcome == protocol.AgentCrewOutcomeFailed {
			continue
		}
		if wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild && strings.TrimSpace(wn.data.WorktreePath) != "" {
			if wn.data.Outcome == protocol.AgentCrewOutcomeSucceeded || len(out) == 0 {
				out = append(out, wn.data.WorktreePath)
			}
		}
	}
	return dedupNonEmptyStrings(out), nil
}

func (c *managedCrewRun) ensureIntegrationWorktree(ctx context.Context) (string, string, string, error) {
	c.mergeMu.Lock()
	defer c.mergeMu.Unlock()
	return c.ensureIntegrationWorktreeLocked(ctx)
}

func (c *managedCrewRun) ensureIntegrationWorktreeLocked(ctx context.Context) (string, string, string, error) {
	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return "", "", "", errors.New("crew run is no longer active")
	}
	existingPath := strings.TrimSpace(c.summary.IntegrationPath)
	existingBranch := strings.TrimSpace(c.summary.IntegrationBranch)
	realCwd := c.realCwd
	baseRef := c.summary.BaseRef
	allowedRoots := append([]string(nil), c.allowedRoots...)
	crewID := c.id
	c.mu.Unlock()

	if existingPath != "" {
		runCwd := agentcli.ResolveWorktreeSubdir(ctx, realCwd, existingPath, allowedRoots)
		return existingPath, existingBranch, runCwd, nil
	}
	info, runCwd, err := agentcli.CreateNamedTaskWorktreeInRoots(ctx, realCwd, crewID, "integration", baseRef, allowedRoots)
	if err != nil {
		return "", "", "", err
	}
	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		rmCtx, rmCancel := context.WithTimeout(context.Background(), 8*time.Second)
		_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, info.Path, allowedRoots)
		rmCancel()
		return "", "", "", errors.New("crew run is no longer active")
	}
	if c.summary.IntegrationPath == "" {
		c.summary.IntegrationPath = info.Path
		c.summary.IntegrationBranch = info.Branch
	}
	finalPath := c.summary.IntegrationPath
	finalBranch := c.summary.IntegrationBranch
	c.mu.Unlock()
	return finalPath, finalBranch, runCwd, nil
}

func (c *managedCrewRun) runCrewIntegrationMerge(ctx context.Context, explicitWorktrees []string) (agentcli.WorktreeMergeReport, error) {
	c.mergeMu.Lock()
	defer c.mergeMu.Unlock()
	return c.runCrewIntegrationMergeLocked(ctx, explicitWorktrees)
}

func (c *managedCrewRun) runCrewIntegrationMergeLocked(ctx context.Context, explicitWorktrees []string) (agentcli.WorktreeMergeReport, error) {
	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return agentcli.WorktreeMergeReport{}, errors.New("crew run is no longer active")
	}
	workerWTs, err := c.collectCandidateWorkerWorktreesLocked(explicitWorktrees)
	if err != nil {
		c.mu.Unlock()
		return agentcli.WorktreeMergeReport{}, err
	}
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	if !c.coordRunning && c.summary.Status != protocol.AgentCrewStatusReadyToApply {
		c.summary.Status = protocol.AgentCrewStatusReviewing
	}
	c.mu.Unlock()

	intPath, intBranch, _, err := c.ensureIntegrationWorktreeLocked(ctx)
	if err != nil {
		return agentcli.WorktreeMergeReport{}, err
	}
	report, err := agentcli.IntegrateWorktreesInRoots(ctx, realCwd, intPath, workerWTs, allowedRoots)
	if err != nil {
		return agentcli.WorktreeMergeReport{}, err
	}

	c.mu.Lock()
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		c.mu.Unlock()
		return agentcli.WorktreeMergeReport{}, errors.New("crew run is no longer active")
	}
	c.summary.IntegrationPath = intPath
	c.summary.IntegrationBranch = intBranch
	c.summary.MergeClean = report.Clean
	c.summary.ConflictFiles = append([]string(nil), report.ConflictFiles...)
	c.summary.TotalChangedFiles = report.ChangedFiles
	c.summary.TotalAdditions = report.Additions
	c.summary.TotalDeletions = report.Deletions
	if !c.closed && !isTerminalCrewStatus(c.summary.Status) && report.Clean && c.allTasksCompletedLocked() && !c.coordRunning && !c.hasOpenGateLocked() {
		c.summary.Status = protocol.AgentCrewStatusReadyToApply
	}
	c.mu.Unlock()
	c.broadcastSnapshot("")
	return report, nil
}

func (c *managedCrewRun) refreshIntegrationStatsIfPresent(ctx context.Context) {
	c.mu.Lock()
	intPath := strings.TrimSpace(c.summary.IntegrationPath)
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	c.mu.Unlock()
	if intPath == "" {
		return
	}
	wts, err := agentcli.ListTaskWorktreesInRoots(ctx, realCwd, allowedRoots)
	if err != nil {
		return
	}
	for _, wt := range wts {
		if agentPathsEqual(wt.Path, intPath) {
			c.mu.Lock()
			c.summary.TotalChangedFiles = wt.ChangedFiles
			c.summary.TotalAdditions = wt.Additions
			c.summary.TotalDeletions = wt.Deletions
			c.mu.Unlock()
			return
		}
	}
}

func (c *managedCrewRun) applyCrewIntegration(ctx context.Context, ownerSessionID string) (string, error) {
	c.mergeMu.Lock()
	mergeMuLocked := true
	defer func() {
		if mergeMuLocked {
			c.mergeMu.Unlock()
		}
	}()

	c.mu.Lock()
	if c.summary.Status == protocol.AgentCrewStatusApplied {
		c.mu.Unlock()
		return "Crew changes have already been applied.", nil
	}
	if c.closed || c.summary.Status == protocol.AgentCrewStatusCancelled {
		c.mu.Unlock()
		return "", errors.New("cannot apply a cancelled Crew run")
	}
	targetWT := strings.TrimSpace(c.summary.IntegrationPath)
	mergeClean := c.summary.MergeClean
	conflicts := append([]string(nil), c.summary.ConflictFiles...)
	hasDirectIntegrationWorker := false
	for _, wn := range c.workers {
		if wn.data.WorktreeMode == protocol.AgentCrewWorktreeIntegration {
			hasDirectIntegrationWorker = true
			break
		}
	}
	workerWTs, _ := c.collectCandidateWorkerWorktreesLocked(nil)
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	c.mu.Unlock()

	if !mergeClean && len(conflicts) > 0 {
		return "", fmt.Errorf("resolve merge conflicts before applying (%s)", strings.Join(conflicts, ", "))
	}

	if targetWT == "" || (!mergeClean && (len(workerWTs) > 0 || !hasDirectIntegrationWorker)) {
		rep, err := c.runCrewIntegrationMergeLocked(ctx, nil)
		if err != nil {
			return "", err
		}
		if !rep.Clean {
			return "", fmt.Errorf("integration merge has conflicts in %s", strings.Join(rep.ConflictFiles, ", "))
		}
		c.mu.Lock()
		targetWT = strings.TrimSpace(c.summary.IntegrationPath)
		c.mu.Unlock()
	}

	c.mu.Lock()
	if c.closed || c.summary.Status == protocol.AgentCrewStatusCancelled {
		c.mu.Unlock()
		return "", errors.New("cannot apply a cancelled Crew run")
	}
	if !c.summary.MergeClean && len(c.summary.ConflictFiles) > 0 {
		conflictStr := strings.Join(c.summary.ConflictFiles, ", ")
		c.mu.Unlock()
		return "", fmt.Errorf("resolve merge conflicts before applying (%s)", conflictStr)
	}
	if !c.summary.MergeClean && !hasDirectIntegrationWorker {
		c.mu.Unlock()
		return "", errors.New("integration merge is not clean")
	}
	c.mu.Unlock()

	cpID := "cp-crew-" + c.id
	cp, cpErr := agentcli.CreateGitCheckpoint(ctx, realCwd, cpID)
	if cpErr != nil {
		return "", fmt.Errorf("create pre-apply git checkpoint: %w", cpErr)
	}
	if cp != nil {
		cp.OwnerSessionID = ownerSessionID
		cp.ExternalGuest = false
		c.mgr.agent.ensureAgentTaskManager().checkpoints.Put(cp)
	} else {
		cpID = ""
	}

	applyMsg, err := agentcli.ApplyTaskWorktreeInRoots(ctx, realCwd, targetWT, allowedRoots)
	if err != nil {
		return "", err
	}

	var toRemove []string
	var revokeDispatches []string
	var cancelFns []context.CancelFunc
	c.mu.Lock()
	c.closed = true
	c.stopCoalesceTimerLocked()
	if c.coordCancel != nil {
		cancelFns = append(cancelFns, c.coordCancel)
	}
	c.summary.CheckpointID = cpID
	c.summary.Status = protocol.AgentCrewStatusApplied
	c.summary.StatusNote = clampCrewNote(applyMsg)
	if targetWT != "" {
		toRemove = append(toRemove, targetWT)
		c.summary.IntegrationPath = ""
	}
	for _, wn := range c.workers {
		if wn.data.KeepOpen {
			continue
		}
		wn.stopped = true
		if wn.turnCancel != nil {
			cancelFns = append(cancelFns, wn.turnCancel)
		}
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
		revokeDispatches = append(revokeDispatches, wn.data.DispatchID)
		if wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild && strings.TrimSpace(wn.data.WorktreePath) != "" {
			toRemove = append(toRemove, wn.data.WorktreePath)
			wn.data.WorktreePath = ""
		}
	}
	if c.cancel != nil && len(revokeDispatches) == len(c.workers) {
		cancelFns = append(cancelFns, c.cancel)
	}
	c.mu.Unlock()

	// Release mergeMu BEFORE waiting on c.wg so any in-flight coordinator RPC
	// waiting on mergeMu can observe c.closed and unwind without deadlocking.
	mergeMuLocked = false
	c.mergeMu.Unlock()

	for _, fn := range cancelFns {
		fn()
	}
	if len(revokeDispatches) == len(c.workers) {
		c.wg.Wait()
	}

	c.mgr.revokeCrewTokens(c.id, "coordinator")
	for _, dID := range revokeDispatches {
		c.mgr.revokeCrewTokens(c.id, dID)
	}
	rmCtx, rmCancel := context.WithTimeout(context.Background(), 20*time.Second)
	for _, wt := range dedupNonEmptyStrings(toRemove) {
		_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, wt, allowedRoots)
	}
	rmCancel()
	c.broadcastSnapshot("")
	return applyMsg, nil
}

func (c *managedCrewRun) forceCancelInternal(reason string, broadcast bool) {
	c.mu.Lock()
	c.closed = true
	c.stopCoalesceTimerLocked()
	runCancel := c.cancel
	coordCancel := c.coordCancel
	var workerCancels []context.CancelFunc
	var bgTaskIDs []string
	if c.coordTask != nil {
		bgTaskIDs = append(bgTaskIDs, c.coordTask.summary.TaskID)
	}
	for i := range c.gates {
		if c.gates[i].Status == "" || c.gates[i].Status == protocol.AgentCrewGateStatusOpen {
			c.gates[i].Status = protocol.AgentCrewGateStatusResolved
			c.gates[i].Resolution = "cancelled"
		}
	}
	for _, wn := range c.workers {
		wn.stopped = true
		if wn.turnCancel != nil {
			workerCancels = append(workerCancels, wn.turnCancel)
		}
		if wn.bgTask != nil {
			bgTaskIDs = append(bgTaskIDs, wn.bgTask.summary.TaskID)
		}
		wn.data.PendingApproval = nil
		wn.data.PendingQuestion = nil
		if !wn.data.KeepOpen {
			wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
		} else if wn.data.Lifecycle == protocol.AgentCrewWorkerLifecycleRunning {
			wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleDormant
		}
	}
	if !isTerminalCrewStatus(c.summary.Status) {
		c.summary.Status = protocol.AgentCrewStatusCancelled
		if strings.TrimSpace(reason) != "" {
			c.summary.StatusNote = clampCrewNote(reason)
		}
	}
	c.recomputeNeedsYouLocked()
	ownerSID := c.ownerSessionID
	c.mu.Unlock()

	c.mgr.revokeCrewTokens(c.id, "")
	if coordCancel != nil {
		coordCancel()
	}
	for _, fn := range workerCancels {
		fn()
	}
	if runCancel != nil {
		runCancel()
	}
	if c.mgr != nil && c.mgr.agent != nil {
		tm := c.mgr.agent.ensureAgentTaskManager()
		for _, tid := range bgTaskIDs {
			_, _ = tm.CancelTask(tid, ownerSID, false)
		}
	}
	if broadcast {
		c.broadcastSnapshot("")
	}
}

func (c *managedCrewRun) discardCrew() {
	c.forceCancelInternal("Discarded Crew run and reclaimed worktrees.", false)
	c.wg.Wait()
	c.mu.Lock()
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	var toRemove []string
	if strings.TrimSpace(c.summary.IntegrationPath) != "" {
		toRemove = append(toRemove, c.summary.IntegrationPath)
		c.summary.IntegrationPath = ""
	}
	for _, wn := range c.workers {
		wn.data.KeepOpen = false
		wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
		if wn.data.WorktreeMode == protocol.AgentCrewWorktreeNewChild && strings.TrimSpace(wn.data.WorktreePath) != "" {
			toRemove = append(toRemove, wn.data.WorktreePath)
			wn.data.WorktreePath = ""
		}
	}
	c.summary.Status = protocol.AgentCrewStatusCancelled
	c.summary.StatusNote = "Discarded Crew worktrees."
	c.mu.Unlock()

	rmCtx, rmCancel := context.WithTimeout(context.Background(), 20*time.Second)
	for _, wt := range dedupNonEmptyStrings(toRemove) {
		_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, wt, allowedRoots)
	}
	rmCancel()
	c.broadcastSnapshot("")
}

func (c *managedCrewRun) watchDiskPolicyLoop(initialMtime int64) {
	_ = initialMtime
	if c == nil || c.mgr == nil || c.mgr.agent == nil {
		return
	}
	interval := agentPolicyWatchInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	bgDone := c.mgr.agent.backgroundContext().Done()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-bgDone:
			return
		case <-ticker.C:
			c.mu.Lock()
			inactive := c.closed || isTerminalCrewStatus(c.summary.Status)
			c.mu.Unlock()
			if inactive {
				return
			}
			// Reload policy directly on each tick (do not skip solely on mtime
			// equality, which misses same-tick/coarse-granularity edits) and
			// fail closed by cancelling active crews if policy loading fails.
			policy, err := c.mgr.agent.loadAgentCLIPolicy()
			if err != nil {
				c.forceCancelInternal("Cancelled due to host AI Agent policy read error.", true)
				c.mgr.CancelCrewsForPolicyChange(agentcli.Policy{Enabled: false}, nil, "", "*")
				return
			}
			ownerExpanded := agentcli.ExpandOwnerPolicyForHostDrives(
				policy,
				c.mgr.agent.effectiveAgentNativeHome(),
				filetransfer.ListLocalDriveRoots(),
			)
			c.mgr.CancelCrewsForPolicyChange(policy, ownerExpanded.AllowedRoots, "", "*")
		}
	}
}

func isCrewAgentDisallowedByPolicy(policy agentcli.Policy, agentID, normDisabled string) bool {
	id := strings.ToLower(strings.TrimSpace(agentID))
	if id == "" {
		return false
	}
	if normDisabled != "" && id == normDisabled {
		return true
	}
	if cfg, exists := policy.FindAgentConfig(id); exists {
		return !cfg.Enabled
	}
	return !isBuiltInAgentID(id)
}

func (m *agentCrewManager) CancelCrewsForPolicyChange(
	policy agentcli.Policy,
	ownerAllowedRoots []string,
	disabledAgentID, removedRoot string,
) {
	if m == nil {
		return
	}
	m.mu.Lock()
	runs := make([]*managedCrewRun, 0, len(m.crews))
	for _, c := range m.crews {
		runs = append(runs, c)
	}
	m.mu.Unlock()

	normDisabled := strings.ToLower(strings.TrimSpace(disabledAgentID))
	for _, c := range runs {
		c.mu.Lock()
		if isTerminalCrewStatus(c.summary.Status) {
			c.mu.Unlock()
			continue
		}
		coordID := strings.ToLower(strings.TrimSpace(c.summary.CoordinatorID))
		cwd := c.realCwd
		c.mu.Unlock()

		revoke := !policy.Enabled || isCrewAgentDisallowedByPolicy(policy, coordID, normDisabled)
		if !revoke && removedRoot != "" && cwd != "" {
			if _, vErr := agentcli.ValidateWorkspaceDir(cwd, ownerAllowedRoots); vErr != nil {
				revoke = true
			}
		}
		if revoke {
			c.forceCancelInternal("Cancelled due to host AI Agent policy revocation.", true)
			continue
		}
		c.stopDisallowedWorkersForPolicy(policy, normDisabled)
	}
}

func (c *managedCrewRun) stopDisallowedWorkersForPolicy(policy agentcli.Policy, normDisabled string) {
	var cancels []context.CancelFunc
	var revokedDispatches []string
	var stoppedLabels []string
	var bgTaskIDs []string
	var wakeTurn func()
	changed := false

	c.mu.Lock()
	ownerSID := c.ownerSessionID
	keepAgents := c.allowedAgents[:0]
	keepIDs := make([]string, 0, len(c.allowedAgents))
	for _, ag := range c.allowedAgents {
		if !isCrewAgentDisallowedByPolicy(policy, ag.ID, normDisabled) {
			keepAgents = append(keepAgents, ag)
			keepIDs = append(keepIDs, ag.ID)
		} else {
			changed = true
		}
	}
	c.allowedAgents = keepAgents
	c.summary.AllowedAgents = keepIDs

	for _, wn := range c.workers {
		if !isCrewAgentDisallowedByPolicy(policy, wn.data.AgentID, normDisabled) {
			continue
		}
		if wn.data.Lifecycle != protocol.AgentCrewWorkerLifecycleExited || !wn.stopped {
			wn.stopped = true
			wn.data.Lifecycle = protocol.AgentCrewWorkerLifecycleExited
			wn.data.Error = "Agent disabled by host policy."
			wn.data.PendingApproval = nil
			wn.data.PendingQuestion = nil
			wn.data.UpdatedAt = c.mgr.nowUnix()
			if wn.turnCancel != nil {
				cancels = append(cancels, wn.turnCancel)
			}
			if wn.bgTask != nil {
				bgTaskIDs = append(bgTaskIDs, wn.bgTask.summary.TaskID)
			}
			revokedDispatches = append(revokedDispatches, wn.data.DispatchID)
			stoppedLabels = append(stoppedLabels, fmt.Sprintf("%s (%s on task %s)", wn.data.DispatchID, wn.data.AgentID, wn.data.TaskID))
			if tn, tOK := c.taskByID[wn.data.TaskID]; tOK && tn.data.Status == protocol.AgentCrewTaskStatusDispatched && tn.data.AssignedDispatchID == wn.data.DispatchID {
				tn.data.Status = protocol.AgentCrewTaskStatusReady
			}
			changed = true
		}
	}
	if changed {
		c.recomputeNeedsYouLocked()
		if len(revokedDispatches) > 0 && !c.closed && !isTerminalCrewStatus(c.summary.Status) {
			evLine := fmt.Sprintf(
				"escalation: policy_revoked — Worker(s) stopped because host policy disabled their agent: %s",
				strings.Join(stoppedLabels, ", "),
			)
			mail := &agentcli.OrchMailItem{
				ID:        "mail-" + protocol.NewID()[:10],
				From:      "host",
				To:        protocol.AgentCrewRoleCoordinator,
				Kind:      "escalation: policy_revoked",
				Body:      evLine,
				CreatedAt: c.mgr.nowUnix(),
			}
			if c.enqueueCoordinatorEventLocked(mail, evLine, "policy_revoked", false) {
				wakeTurn = c.prepareCoordinatorWakeTurnLocked()
			}
		}
	}
	c.mu.Unlock()

	for _, dID := range revokedDispatches {
		c.mgr.revokeCrewTokens(c.id, dID)
	}
	for _, fn := range cancels {
		fn()
	}
	if len(bgTaskIDs) > 0 && c.mgr != nil && c.mgr.agent != nil {
		tm := c.mgr.agent.ensureAgentTaskManager()
		for _, tid := range bgTaskIDs {
			_, _ = tm.CancelTask(tid, ownerSID, false)
		}
	}
	if changed {
		c.broadcastSnapshot("")
	}
	if wakeTurn != nil {
		go wakeTurn()
	}
}
