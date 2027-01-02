package agentapp

import (
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

var agentSteerTeardownWaitTimeout = 3 * time.Second

type activeSessionRun struct {
	runID   string
	taskID  string
	agentID string
	convID  string
	runGen  uint64
	done    chan struct{}
}

// acquireAgentRunInFlight acquires a per-run execution slot on the session,
// awaiting bounded teardown if the exact same runID was previously cancelled.
func (s *liveSession) acquireAgentRunInFlight(runID string) (uint64, func(), bool) {
	return s.acquireAgentRunSlot(runID, "", "", "")
}

func (s *liveSession) acquireAgentRunSlot(runID, taskID, agentID, convID string) (uint64, func(), bool) {
	trimmed := strings.TrimSpace(runID)
	if s == nil || trimmed == "" {
		return 0, nil, false
	}

	s.agentMu.Lock()
	if s.agentClosed {
		s.agentMu.Unlock()
		return 0, nil, false
	}
	if existing := s.agentActiveRuns[trimmed]; existing != nil {
		waitDone := existing.done
		priorCancelled := waitDone != nil && s.isAgentRunCancelledLocked(existing.runID, existing.runGen)
		s.agentMu.Unlock()
		if !priorCancelled {
			return 0, nil, false
		}
		waitTimeout := agentSteerTeardownWaitTimeout
		if waitTimeout <= 0 {
			waitTimeout = 3 * time.Second
		}
		timer := time.NewTimer(waitTimeout)
		select {
		case <-waitDone:
		case <-s.sessionContext().Done():
		case <-timer.C:
		}
		timer.Stop()

		s.agentMu.Lock()
		if s.agentClosed || s.agentActiveRuns[trimmed] != nil {
			s.agentMu.Unlock()
			return 0, nil, false
		}
	}

	runGen := s.agentRunGen
	entry := &activeSessionRun{
		runID:   trimmed,
		taskID:  strings.TrimSpace(taskID),
		agentID: strings.TrimSpace(agentID),
		convID:  strings.TrimSpace(convID),
		runGen:  runGen,
		done:    make(chan struct{}),
	}
	if s.agentActiveRuns == nil {
		s.agentActiveRuns = make(map[string]*activeSessionRun)
	}
	s.agentActiveRuns[trimmed] = entry
	s.agentMu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			s.agentMu.Lock()
			if s.agentActiveRuns[trimmed] == entry {
				delete(s.agentActiveRuns, trimmed)
			}
			s.agentMu.Unlock()
			close(entry.done)
		})
	}
	return runGen, release, true
}

func (s *liveSession) updateActiveRunMeta(runID, taskID, agentID, convID string) {
	if s == nil {
		return
	}
	trimmedRun := strings.TrimSpace(runID)
	trimmedTask := strings.TrimSpace(taskID)
	trimmedAgent := strings.TrimSpace(agentID)
	trimmedConv := strings.TrimSpace(convID)

	s.agentMu.Lock()
	if entry := s.agentActiveRuns[trimmedRun]; entry != nil {
		if trimmedTask != "" {
			entry.taskID = trimmedTask
		}
		if trimmedAgent != "" {
			entry.agentID = trimmedAgent
		}
		if trimmedConv != "" {
			entry.convID = trimmedConv
		}
	}
	if trimmedRun != "" && s.agentFocusRunID == trimmedRun && s.agentFocusConvID == "" && trimmedConv != "" {
		s.agentFocusConvID = trimmedConv
	}
	s.agentMu.Unlock()
}

// awaitCancelledRunsForSteer waits up to agentSteerTeardownWaitTimeout for any
// already-cancelled run on the same conversation (or task ID) to complete its
// subprocess teardown before CreateTask / RunStream starts the replacement turn.
// Uncancelled runs in other conversations are never waited on.
func (s *liveSession) awaitCancelledRunsForSteer(currentRunID, taskID, agentID, convID string) {
	if s == nil {
		return
	}
	normRun := strings.TrimSpace(currentRunID)
	normTask := strings.TrimSpace(taskID)
	normAgent := strings.TrimSpace(agentID)
	normConv := strings.TrimSpace(convID)

	var waitList []chan struct{}
	s.agentMu.Lock()
	for _, other := range s.agentActiveRuns {
		if other == nil || other.runID == normRun || other.done == nil {
			continue
		}
		if !s.isAgentRunCancelledLocked(other.runID, other.runGen) {
			continue
		}
		sameTask := normTask != "" && (other.taskID == normTask || other.runID == normTask)
		sameAgent := normAgent == "" || other.agentID == "" || strings.EqualFold(other.agentID, normAgent)
		sameConv := (normConv != "" && other.convID == normConv && sameAgent) || (normConv == "" && other.convID == "" && sameAgent)
		if sameTask || sameConv {
			waitList = append(waitList, other.done)
		}
	}
	s.agentMu.Unlock()

	if len(waitList) == 0 {
		return
	}
	waitTimeout := agentSteerTeardownWaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = 3 * time.Second
	}
	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()
	for _, ch := range waitList {
		select {
		case <-ch:
		case <-s.sessionContext().Done():
			return
		case <-timer.C:
			return
		}
	}
}

func (s *liveSession) hasActiveRunForConversationLocked(agentID, convID string) bool {
	normConv := strings.TrimSpace(convID)
	if s == nil || normConv == "" {
		return false
	}
	normAgent := strings.TrimSpace(agentID)
	for _, ar := range s.agentActiveRuns {
		if ar == nil || s.isAgentRunCancelledLocked(ar.runID, ar.runGen) {
			continue
		}
		if ar.convID == normConv && (normAgent == "" || ar.agentID == "" || strings.EqualFold(ar.agentID, normAgent)) {
			return true
		}
	}
	return false
}

func (s *liveSession) hasActiveRunForConversation(agentID, convID string) bool {
	if s == nil || strings.TrimSpace(convID) == "" {
		return false
	}
	s.agentMu.Lock()
	active := s.hasActiveRunForConversationLocked(agentID, convID)
	s.agentMu.Unlock()
	return active
}

func (s *liveSession) isConversationActivelyManaged(agentID, convID string) bool {
	normConv := strings.TrimSpace(convID)
	if s == nil || normConv == "" {
		return false
	}
	if s.hasActiveRunForConversation(agentID, normConv) {
		return true
	}
	if s.agent != nil {
		if mgr := s.agent.ensureAgentTaskManager(); mgr != nil && mgr.HasActiveConversation(agentID, normConv) {
			return true
		}
	}
	return false
}

func (s *liveSession) noteAgentHistoryLoadTarget(agentID, convID string) uint64 {
	if s == nil {
		return 0
	}
	normConv := strings.TrimSpace(convID)
	var prev *agentHistoryWatcher
	s.agentMu.Lock()
	s.agentHistoryWatchSeq++
	seq := s.agentHistoryWatchSeq
	s.agentFocusSeq++
	s.agentFocusAgentID = strings.TrimSpace(agentID)
	s.agentFocusConvID = normConv
	s.agentFocusRunID = ""
	if s.agentHistoryWatch != nil && s.agentHistoryWatch.convID != normConv {
		prev = s.agentHistoryWatch
		s.agentHistoryWatch = nil
	}
	s.agentMu.Unlock()
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	return seq
}

func (s *liveSession) noteAgentRunFocus(runID, agentID, convID string) {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	s.agentFocusSeq++
	s.agentFocusAgentID = strings.TrimSpace(agentID)
	s.agentFocusConvID = strings.TrimSpace(convID)
	s.agentFocusRunID = strings.TrimSpace(runID)
	s.agentMu.Unlock()
}

func (s *liveSession) stopAgentHistoryWatchForConversation(convID string) {
	normConv := strings.TrimSpace(convID)
	if s == nil || normConv == "" {
		return
	}
	s.agentMu.Lock()
	if s.agentHistoryWatch == nil || s.agentHistoryWatch.convID != normConv {
		s.agentMu.Unlock()
		return
	}
	s.agentHistoryWatchSeq++
	w := s.agentHistoryWatch
	s.agentHistoryWatch = nil
	s.agentMu.Unlock()
	if w.cancel != nil {
		w.cancel()
		if w.done != nil {
			select {
			case <-w.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}

func (s *liveSession) cancelActiveHistoryWatchKeepSeq() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	w := s.agentHistoryWatch
	s.agentHistoryWatch = nil
	s.agentMu.Unlock()
	if w != nil && w.cancel != nil {
		w.cancel()
		if w.done != nil {
			select {
			case <-w.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}

func (s *liveSession) isCurrentHistoryWatchSeq(watchSeq uint64) bool {
	if s == nil || s.isAgentClosed() {
		return false
	}
	s.agentMu.Lock()
	ok := s.agentHistoryWatchSeq == watchSeq
	s.agentMu.Unlock()
	return ok
}

func (s *liveSession) shouldResumeHistoryWatchForRun(runID, convID string) bool {
	if s == nil {
		return false
	}
	normRun := strings.TrimSpace(runID)
	normConv := strings.TrimSpace(convID)
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentClosed || s.agentHistoryWatch != nil {
		return false
	}
	if s.agentFocusSeq == 0 {
		return true
	}
	if normRun != "" && s.agentFocusRunID == normRun {
		return true
	}
	if normConv != "" && s.agentFocusConvID == normConv {
		return true
	}
	return false
}

func (s *liveSession) findVisibleActiveTaskByConversation(agentID, convID string) *managedAgentTask {
	if s == nil || s.agent == nil || strings.TrimSpace(convID) == "" {
		return nil
	}
	mgr := s.agent.ensureAgentTaskManager()
	if mgr == nil {
		return nil
	}
	return mgr.FindActiveTaskByConversationForSession(agentID, convID, s.id, !s.isOwnerSession())
}

func stripTrailingPartialAssistantMessages(res agentcli.TranscriptResult) agentcli.TranscriptResult {
	out := res
	out.InProgress = false
	out.ActiveUntil = time.Time{}
	if len(res.Messages) == 0 {
		return out
	}
	msgs := make([]protocol.AgentHistoryMessage, len(res.Messages))
	copy(msgs, res.Messages)
	for len(msgs) > 0 {
		last := msgs[len(msgs)-1]
		if strings.EqualFold(strings.TrimSpace(last.Role), "assistant") && last.InProgress {
			msgs = msgs[:len(msgs)-1]
			if out.TotalMessages > len(msgs) {
				out.TotalMessages--
			}
			continue
		}
		break
	}
	for i := range msgs {
		msgs[i].InProgress = false
	}
	out.Messages = msgs
	return out
}

func (a *agent) broadcastOwnerTaskUpdate(
	origin *liveSession,
	task *managedAgentTask,
	sum protocol.AgentTaskSummary,
	alreadyNotified map[string]bool,
) {
	if task == nil {
		return
	}
	task.mu.Lock()
	isGuest := task.externalGuest
	task.mu.Unlock()
	if isGuest {
		return
	}

	msg := protocol.AgentMessage{
		Type:   protocol.AgentMsgTaskUpdate,
		TaskID: sum.TaskID,
		Task:   &sum,
	}

	sent := make(map[string]bool, len(alreadyNotified)+2)
	for sid, ok := range alreadyNotified {
		if ok && sid != "" {
			sent[sid] = true
		}
	}
	seenSession := make(map[*liveSession]bool, 4)

	deliverToOwnerSession := func(ls *liveSession) {
		if ls == nil || seenSession[ls] || !ls.isOwnerSession() || ls.isAgentClosed() {
			return
		}
		seenSession[ls] = true
		if ls.id != "" && sent[ls.id] {
			return
		}
		if ls.id != "" {
			sent[ls.id] = true
		}
		if sub := task.subscriberForSession(ls.id); sub != nil {
			if sub.deliver(msg) {
				return
			}
		}
		ls.sendAgentMsg(msg)
	}

	if origin != nil {
		deliverToOwnerSession(origin)
	}
	if a != nil {
		for _, ls := range a.allLiveSessionsSnapshot() {
			if ls != nil && ls.agentChannelAllowed() {
				deliverToOwnerSession(ls)
			}
		}
	}
}

func (s *liveSession) broadcastOwnerTaskUpdate(
	task *managedAgentTask,
	sum protocol.AgentTaskSummary,
	alreadyNotified map[string]bool,
) {
	if s == nil {
		return
	}
	s.agent.broadcastOwnerTaskUpdate(s, task, sum, alreadyNotified)
}
