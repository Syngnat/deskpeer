package agentapp

import (
	"errors"
	"fmt"
	"strings"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (c *managedCrewRun) selectWorkerAgentLocked(requestedID, taskPreferredID string) (agentcli.DetectedAgent, error) {
	if len(c.allowedAgents) == 0 {
		return agentcli.DetectedAgent{}, errors.New("no enabled stream-capable AI Agents in Crew pool")
	}
	cand := strings.TrimSpace(requestedID)
	if cand == "" || strings.EqualFold(cand, "auto") {
		cand = strings.TrimSpace(taskPreferredID)
	}
	if cand == "" || strings.EqualFold(cand, "auto") {
		chosen := c.allowedAgents[c.autoRouteIdx%len(c.allowedAgents)]
		c.autoRouteIdx++
		return chosen, nil
	}
	for _, ag := range c.allowedAgents {
		if strings.EqualFold(ag.ID, cand) {
			return ag, nil
		}
	}
	return agentcli.DetectedAgent{}, fmt.Errorf("agent %q is not in this Crew's allowed agent pool", cand)
}

func (c *managedCrewRun) createOrUpsertTaskLocked(
	explicitID, title, spec string,
	deps []string,
	agentID, role string,
) (*crewTaskNode, error) {
	cleanID := strings.TrimSpace(explicitID)
	if cleanID == "" {
		for {
			c.nextTaskSeq++
			cand := fmt.Sprintf("task-%d", c.nextTaskSeq)
			if _, exists := c.taskByID[cand]; !exists {
				cleanID = cand
				break
			}
		}
	}
	if len(cleanID) > 256 {
		return nil, errors.New("task_id exceeds maximum length")
	}
	cleanDeps := dedupNonEmptyStrings(deps)
	for _, d := range cleanDeps {
		if d == cleanID {
			return nil, fmt.Errorf("task %q cannot depend on itself", cleanID)
		}
	}
	normRole := strings.ToLower(strings.TrimSpace(role))
	if normRole == "" {
		normRole = protocol.AgentCrewRoleWorker
	}
	if existing, ok := c.taskByID[cleanID]; ok {
		if strings.TrimSpace(title) != "" {
			existing.data.Title = strings.TrimSpace(title)
		}
		if strings.TrimSpace(spec) != "" {
			existing.data.Spec = strings.TrimSpace(spec)
		}
		if len(cleanDeps) > 0 {
			existing.data.Deps = cleanDeps
		}
		if strings.TrimSpace(agentID) != "" {
			existing.data.AgentID = strings.TrimSpace(agentID)
		}
		if strings.TrimSpace(role) != "" {
			existing.data.Role = normRole
		}
		return existing, nil
	}
	node := &crewTaskNode{
		data: protocol.AgentCrewTask{
			TaskID:  cleanID,
			Title:   firstNonEmptyCrew(title, cleanID),
			Spec:    strings.TrimSpace(spec),
			Deps:    cleanDeps,
			AgentID: strings.TrimSpace(agentID),
			Role:    normRole,
			Status:  protocol.AgentCrewTaskStatusPending,
		},
	}
	c.tasks = append(c.tasks, node)
	c.taskByID[cleanID] = node
	return node, nil
}

func (c *managedCrewRun) validateDAGAndRecomputeLocked() error {
	for _, tn := range c.tasks {
		for _, depID := range tn.data.Deps {
			if _, ok := c.taskByID[depID]; !ok {
				return fmt.Errorf("task %q depends on unknown task %q", tn.data.TaskID, depID)
			}
		}
	}
	color := make(map[string]int, len(c.tasks))
	var visit func(id string) error
	visit = func(id string) error {
		switch color[id] {
		case 1:
			return fmt.Errorf("dependency cycle detected involving task %q", id)
		case 2:
			return nil
		}
		color[id] = 1
		if node, ok := c.taskByID[id]; ok {
			for _, dep := range node.data.Deps {
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		color[id] = 2
		return nil
	}
	for _, tn := range c.tasks {
		if err := visit(tn.data.TaskID); err != nil {
			return err
		}
	}
	c.recomputeTaskReadinessLocked()
	return nil
}

func (c *managedCrewRun) recomputeTaskReadinessLocked() {
	changed := true
	for changed {
		changed = false
		for _, tn := range c.tasks {
			switch tn.data.Status {
			case protocol.AgentCrewTaskStatusCompleted,
				protocol.AgentCrewTaskStatusDispatched,
				protocol.AgentCrewTaskStatusFailed:
				continue
			}
			if tn.data.CircuitBroken {
				if tn.data.Status != protocol.AgentCrewTaskStatusFailed {
					tn.data.Status = protocol.AgentCrewTaskStatusFailed
					changed = true
				}
				continue
			}
			allDone := true
			anyHardBlocked := false
			for _, depID := range tn.data.Deps {
				dep, ok := c.taskByID[depID]
				depSatisfied := ok && (dep.data.Status == protocol.AgentCrewTaskStatusCompleted ||
					(dep.everCompleted && !dep.data.CircuitBroken && dep.data.Status != protocol.AgentCrewTaskStatusFailed))
				if !depSatisfied {
					allDone = false
				}
				if ok && (dep.data.CircuitBroken || dep.data.Status == protocol.AgentCrewTaskStatusBlocked) {
					anyHardBlocked = true
				}
			}
			var want string
			switch {
			case anyHardBlocked:
				want = protocol.AgentCrewTaskStatusBlocked
			case allDone:
				want = protocol.AgentCrewTaskStatusReady
			default:
				want = protocol.AgentCrewTaskStatusPending
			}
			if tn.data.Status != want {
				tn.data.Status = want
				changed = true
			}
		}
	}
}

func (c *managedCrewRun) recordTaskFailureLocked(tn *crewTaskNode, wn *crewWorkerNode, errSummary string) {
	if tn == nil {
		return
	}
	if wn != nil {
		if wn.failureCounted {
			return
		}
		wn.failureCounted = true
	}
	tn.data.FailureCount++
	if strings.TrimSpace(errSummary) != "" {
		tn.data.Result = clampCrewNote(errSummary)
	}
	if tn.data.FailureCount >= maxCrewTaskFailures {
		tn.data.CircuitBroken = true
	}
	tn.data.Status = protocol.AgentCrewTaskStatusFailed
	c.recomputeTaskReadinessLocked()
}

func (c *managedCrewRun) dependencyContextLocked(tn *crewTaskNode) string {
	if tn == nil || len(tn.data.Deps) == 0 {
		return ""
	}
	var lines []string
	for _, depID := range tn.data.Deps {
		if dep, ok := c.taskByID[depID]; ok {
			res := strings.TrimSpace(dep.data.Result)
			if res == "" {
				res = "(completed)"
			}
			lines = append(lines, fmt.Sprintf("- %s (%s): %s", dep.data.TaskID, dep.data.Title, res))
		}
	}
	return strings.Join(lines, "\n")
}

func (c *managedCrewRun) enqueueCoordinatorEventLocked(mail *agentcli.OrchMailItem, eventLine, reason string, immediate bool) (wakeNow bool) {
	if c.closed || isTerminalCrewStatus(c.summary.Status) {
		return false
	}
	if mail != nil {
		c.coordInbox = append(c.coordInbox, *mail)
	}
	if strings.TrimSpace(eventLine) != "" {
		c.coordEvents = append(c.coordEvents, strings.TrimSpace(eventLine))
	}
	c.pendingWake = true
	if c.pendingWakeReason == "" || immediate {
		c.pendingWakeReason = reason
	}
	if c.coordRunning || c.hasOpenGateLocked() {
		return false
	}
	if immediate || c.countRunningWorkersLocked() == 0 {
		c.stopCoalesceTimerLocked()
		return true
	}
	if !c.coalesceArmed {
		c.coalesceArmed = true
		win := c.mgr.coalesceWindow
		if win <= 0 {
			win = defaultCrewWakeCoalesceWindow
		}
		c.coalesceTimer = c.mgr.clock.AfterFunc(win, func() {
			c.onCoalesceTimerFired()
		})
	}
	return false
}

func (c *managedCrewRun) stopCoalesceTimerLocked() {
	if c.coalesceTimer != nil {
		c.coalesceTimer.Stop()
		c.coalesceTimer = nil
	}
	c.coalesceArmed = false
}

func (c *managedCrewRun) onCoalesceTimerFired() {
	c.mu.Lock()
	c.coalesceTimer = nil
	c.coalesceArmed = false
	shouldWake := !c.closed && !isTerminalCrewStatus(c.summary.Status) &&
		c.pendingWake && !c.coordRunning && !c.hasOpenGateLocked()
	var wakeTurn func()
	if shouldWake {
		wakeTurn = c.prepareCoordinatorWakeTurnLocked()
	}
	c.mu.Unlock()
	if wakeTurn != nil {
		go wakeTurn()
	}
}

func dedupNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		if t := strings.TrimSpace(raw); t != "" {
			if _, dup := seen[t]; !dup {
				seen[t] = struct{}{}
				out = append(out, t)
			}
		}
	}
	return out
}

func firstNonEmptyCrew(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
