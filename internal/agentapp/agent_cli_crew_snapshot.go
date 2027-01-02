package agentapp

import (
	"context"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func clampCrewMaxParallel(v int) int {
	if v <= 0 {
		return defaultCrewMaxParallel
	}
	if v > protocol.AgentMaxCrewParallel {
		return protocol.AgentMaxCrewParallel
	}
	return v
}

func clampCrewNote(raw string) string {
	return truncateUTF8String(strings.TrimSpace(raw), protocol.AgentMaxCrewNoteBytes)
}

func (c *managedCrewRun) addSubscriber(s *liveSession) {
	if c == nil || s == nil || !s.isOwnerSession() {
		return
	}
	c.mu.Lock()
	if c.subscribers == nil {
		c.subscribers = make(map[*liveSession]struct{})
	}
	c.subscribers[s] = struct{}{}
	c.mu.Unlock()
}

func (c *managedCrewRun) recomputeNeedsYouLocked() int {
	count := 0
	for _, g := range c.gates {
		if g.Status == "" || g.Status == protocol.AgentCrewGateStatusOpen {
			count++
		}
	}
	for _, w := range c.workers {
		if w.data.PendingApproval != nil && w.data.PendingApproval.ID != "" && w.data.PendingApproval.Decision == "" {
			count++
		}
		if w.data.PendingQuestion != nil && w.data.PendingQuestion.ID != "" && w.data.PendingQuestion.Status == "" {
			count++
		}
	}
	c.summary.NeedsYouCount = count
	if !isTerminalCrewStatus(c.summary.Status) && c.summary.Status != protocol.AgentCrewStatusReadyToApply {
		if count > 0 && !c.coordRunning {
			c.summary.Status = protocol.AgentCrewStatusNeedsYou
		} else if count == 0 && c.summary.Status == protocol.AgentCrewStatusNeedsYou {
			if c.coordRunning {
				c.summary.Status = protocol.AgentCrewStatusWakingBrain
			} else if c.countRunningWorkersLocked() > 0 {
				c.summary.Status = protocol.AgentCrewStatusWaitingWorkers
			}
		}
	}
	return count
}

func (c *managedCrewRun) hasOpenGateLocked() bool {
	for _, g := range c.gates {
		if g.Status == "" || g.Status == protocol.AgentCrewGateStatusOpen {
			return true
		}
	}
	return false
}

func (c *managedCrewRun) countRunningWorkersLocked() int {
	n := 0
	for _, w := range c.workers {
		if w.data.Lifecycle == protocol.AgentCrewWorkerLifecycleRunning {
			n++
		}
	}
	return n
}

func (c *managedCrewRun) snapshotLocked() protocol.AgentCrewRunSummary {
	c.recomputeNeedsYouLocked()
	cp := c.summary
	cp.AllowedAgents = append([]string(nil), c.summary.AllowedAgents...)
	cp.ConflictFiles = append([]string(nil), c.summary.ConflictFiles...)
	if len(c.tasks) > 0 {
		cp.Tasks = make([]protocol.AgentCrewTask, len(c.tasks))
		for i, tn := range c.tasks {
			tCopy := tn.data
			tCopy.Deps = append([]string(nil), tn.data.Deps...)
			cp.Tasks[i] = tCopy
		}
	} else {
		cp.Tasks = nil
	}
	if len(c.workers) > 0 {
		cp.Workers = make([]protocol.AgentCrewWorker, len(c.workers))
		for i, wn := range c.workers {
			wCopy := wn.data
			if wn.data.PendingApproval != nil {
				ap := *wn.data.PendingApproval
				ap.Options = append([]protocol.AgentApprovalOption(nil), wn.data.PendingApproval.Options...)
				wCopy.PendingApproval = &ap
			}
			if wn.data.PendingQuestion != nil {
				qp := *wn.data.PendingQuestion
				qp.Questions = append([]protocol.AgentQuestionItem(nil), wn.data.PendingQuestion.Questions...)
				qp.Answers = append([]protocol.AgentQuestionAnswerItem(nil), wn.data.PendingQuestion.Answers...)
				wCopy.PendingQuestion = &qp
			}
			cp.Workers[i] = wCopy
		}
	} else {
		cp.Workers = nil
	}
	if len(c.gates) > 0 {
		cp.Gates = make([]protocol.AgentCrewGate, len(c.gates))
		for i, g := range c.gates {
			gCopy := g
			gCopy.Options = append([]string(nil), g.Options...)
			cp.Gates[i] = gCopy
		}
	} else {
		cp.Gates = nil
	}
	return cp
}

func (c *managedCrewRun) broadcastSnapshot(reqID string) protocol.AgentCrewRunSummary {
	c.mu.Lock()
	c.summary.UpdatedAt = c.mgr.nowUnix()
	snap := c.snapshotLocked()
	targets := make([]*liveSession, 0, len(c.subscribers)+2)
	seen := make(map[*liveSession]struct{}, len(c.subscribers)+2)
	for ls := range c.subscribers {
		if ls != nil {
			seen[ls] = struct{}{}
			targets = append(targets, ls)
		}
	}
	c.mu.Unlock()

	if c.mgr != nil && c.mgr.agent != nil {
		a := c.mgr.agent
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
				seen[a.current] = struct{}{}
				targets = append(targets, a.current)
			}
		}
		a.mu.Unlock()
	}

	for i, ls := range targets {
		if ls == nil || !ls.isOwnerSession() || ls.isAgentClosed() {
			continue
		}
		rID := ""
		if i == 0 {
			rID = reqID
		}
		snapCopy := snap
		ls.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgCrewSnapshot,
			RequestID: rID,
			Cwd:       snap.Cwd,
			CrewID:    snap.CrewID,
			Crew:      &snapCopy,
		})
	}
	return snap
}

func (c *managedCrewRun) allowedAgentDescriptors() []protocol.AgentDescriptor {
	c.mu.Lock()
	agents := append([]agentcli.DetectedAgent(nil), c.allowedAgents...)
	c.mu.Unlock()

	out := make([]protocol.AgentDescriptor, 0, len(agents))
	for _, ag := range agents {
		out = append(out, protocol.AgentDescriptor{
			ID:             ag.ID,
			Name:           ag.Name,
			Kind:           ag.Kind,
			Version:        ag.Version,
			Available:      ag.Available,
			Disabled:       !ag.Enabled,
			SupportsStream: ag.SupportsStream,
			SupportsPty:    ag.SupportsPTY,
			DefaultMode:    ag.DefaultMode,
			DefaultModel:   ag.DefaultModel,
		})
	}
	return out
}

func (c *managedCrewRun) computeWorkerDiffStats(wn *crewWorkerNode) (files, additions, deletions int) {
	c.mu.Lock()
	if c.closed || wn.stopped || c.ctx == nil || c.ctx.Err() != nil {
		c.mu.Unlock()
		return 0, 0, 0
	}
	parentCtx := c.ctx
	wtPath := strings.TrimSpace(wn.data.WorktreePath)
	wtMode := wn.data.WorktreeMode
	realCwd := c.realCwd
	allowedRoots := append([]string(nil), c.allowedRoots...)
	c.mu.Unlock()

	if wtPath == "" {
		return 0, 0, 0
	}
	ctx, cancel := context.WithTimeout(parentCtx, 6*time.Second)
	defer cancel()
	if wtMode == protocol.AgentCrewWorktreeNewChild || wtMode == protocol.AgentCrewWorktreeIntegration {
		if list, err := agentcli.ListTaskWorktreesInRoots(ctx, realCwd, allowedRoots); err == nil {
			for _, item := range list {
				if agentPathsEqual(item.Path, wtPath) {
					return item.ChangedFiles, item.Additions, item.Deletions
				}
			}
		}
	}
	diff, err := agentcli.GitDiffInRoots(ctx, wtPath, "", allowedRoots)
	if err != nil {
		return 0, 0, 0
	}
	return diff.TotalFiles, diff.TotalAdditions, diff.TotalDeletions
}
