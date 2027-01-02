package main

import (
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

type agentDetachedRun struct {
	runID          string
	taskID         string
	agentID        string
	agentName      string
	cwd            string
	conversationID string
	prompt         string
	attachments    []uibridge.AgentAttachmentState
	startedAt      time.Time
	worktreePath   string
	worktreeBranch string
	finished       bool
}

func isActiveAgentTaskStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case protocol.AgentTaskStatusRunning,
		protocol.AgentTaskStatusAwaitingApproval,
		protocol.AgentTaskStatusAwaitingInput:
		return true
	default:
		return false
	}
}

func cleanTaskPromptTitle(title string) string {
	return uibridge.SanitizeAgentSessionTitle(title, "")
}

func deriveAgentHistoryTitle(raw string) string {
	return uibridge.SanitizeAgentSessionTitle(raw, "")
}

func promptsMatchForActiveTurn(diskText, activePrompt string) bool {
	d := strings.TrimSpace(strings.ReplaceAll(diskText, "\r\n", "\n"))
	a := strings.TrimSpace(strings.ReplaceAll(activePrompt, "\r\n", "\n"))
	if d == "" || a == "" {
		return false
	}
	if d == a || strings.HasPrefix(d, a) {
		return true
	}
	dFlat := strings.Join(strings.Fields(d), " ")
	aFlat := strings.Join(strings.Fields(a), " ")
	if dFlat == aFlat || strings.HasPrefix(dFlat, aFlat) {
		return true
	}
	if prefix, ok := strings.CutSuffix(aFlat, "..."); ok {
		prefix = strings.TrimSpace(prefix)
		if len([]rune(prefix)) >= 12 && strings.HasPrefix(dFlat, prefix) {
			return true
		}
	}
	return false
}

func (as *sessionAgentState) rememberRunMetadataLocked(
	runID, taskID, agentID, agentName, cwd, convID, prompt string,
	attachments []uibridge.AgentAttachmentState,
	startedAt time.Time,
) *agentDetachedRun {
	rid := strings.TrimSpace(runID)
	if as == nil || rid == "" {
		return nil
	}
	if as.backgroundRuns == nil {
		as.backgroundRuns = make(map[string]*agentDetachedRun)
	}
	bg, exists := as.backgroundRuns[rid]
	if !exists || bg == nil {
		bg = &agentDetachedRun{runID: rid}
		as.backgroundRuns[rid] = bg
		as.backgroundOrder = append(as.backgroundOrder, rid)
		if len(as.backgroundOrder) > maxDiscardedAgentRuns {
			evict := as.backgroundOrder[0]
			as.backgroundOrder = as.backgroundOrder[1:]
			if evict != rid {
				delete(as.backgroundRuns, evict)
			}
		}
	}
	if tid := strings.TrimSpace(taskID); tid != "" {
		bg.taskID = tid
	} else if bg.taskID == "" {
		bg.taskID = rid
	}
	if aid := strings.TrimSpace(agentID); aid != "" && bg.agentID == "" {
		bg.agentID = aid
	}
	if aname := strings.TrimSpace(agentName); aname != "" && bg.agentName == "" {
		bg.agentName = aname
	}
	if c := strings.TrimSpace(cwd); c != "" && bg.cwd == "" {
		bg.cwd = c
	}
	if cid := strings.TrimSpace(convID); cid != "" {
		bg.conversationID = cid
	}
	if p := strings.TrimSpace(prompt); p != "" && bg.prompt == "" {
		bg.prompt = p
	}
	if len(attachments) > 0 && len(bg.attachments) == 0 {
		bg.attachments = append([]uibridge.AgentAttachmentState(nil), attachments...)
	}
	if !startedAt.IsZero() && bg.startedAt.IsZero() {
		bg.startedAt = startedAt
	}
	return bg
}

func (as *sessionAgentState) findBackgroundRunLocked(runID, taskID string) *agentDetachedRun {
	if as == nil || len(as.backgroundRuns) == 0 {
		return nil
	}
	rid := strings.TrimSpace(runID)
	tid := strings.TrimSpace(taskID)
	if rid != "" {
		if bg := as.backgroundRuns[rid]; bg != nil {
			return bg
		}
	}
	if tid != "" {
		if bg := as.backgroundRuns[tid]; bg != nil {
			return bg
		}
	}
	for _, bg := range as.backgroundRuns {
		if bg == nil {
			continue
		}
		if (rid != "" && (bg.runID == rid || bg.taskID == rid)) ||
			(tid != "" && (bg.taskID == tid || bg.runID == tid)) {
			return bg
		}
	}
	return nil
}

func (as *sessionAgentState) markBackgroundRunFinishedLocked(runOrTaskID string) {
	if bg := as.findBackgroundRunLocked(runOrTaskID, runOrTaskID); bg != nil {
		bg.finished = true
	}
}

func (as *sessionAgentState) isActiveCrewCoordinatorEventLocked(taskID, runID string) bool {
	if as == nil || as.crew == nil || as.crew.inspectingDispatchID != "" {
		return false
	}
	idx := findCrewIndexLocked(as.crew, as.crew.activeCrewID)
	if idx < 0 {
		return false
	}
	coordTID := strings.TrimSpace(as.crew.crews[idx].CoordinatorTaskID)
	if coordTID == "" {
		return false
	}
	return (taskID != "" && taskID == coordTID) || (runID != "" && runID == coordTID)
}

func (as *sessionAgentState) shouldIsolateStreamEventLocked(taskID, runID string) bool {
	if as == nil {
		return false
	}
	if (runID != "" && as.isRunDiscardedLocked(runID)) ||
		(taskID != "" && as.isRunDiscardedLocked(taskID)) {
		return true
	}
	if as.activeRunID != "" && runID != "" && runID != as.activeRunID {
		if as.cockpit != nil && taskID != "" && as.cockpit.activeTaskID == taskID {
			return false
		}
		if as.isActiveCrewCoordinatorEventLocked(taskID, runID) {
			return false
		}
		return true
	}
	return false
}

func (as *sessionAgentState) detachActiveRunForNavigationLocked() {
	if as == nil {
		return
	}
	ck := as.ensureCockpitLocked()
	runID := strings.TrimSpace(as.activeRunID)
	if runID == "" {
		ck.activeTaskID = ""
		return
	}
	taskID := nonEmptyString(strings.TrimSpace(ck.activeTaskID), runID)
	agentID, agentName := as.currentAgentIdentityLocked()
	var prompt string
	var attachments []uibridge.AgentAttachmentState
	var startedAt time.Time
	for i := len(as.messages) - 1; i >= 0; i-- {
		m := as.messages[i]
		if m == nil || m.runID != runID {
			continue
		}
		if m.role == "user" && prompt == "" && len(attachments) == 0 {
			prompt = m.text
			if len(m.attachments) > 0 {
				attachments = append([]uibridge.AgentAttachmentState(nil), m.attachments...)
			}
		}
		if m.role == "assistant" {
			if strings.TrimSpace(m.agentID) != "" {
				agentID = strings.TrimSpace(m.agentID)
			}
			if strings.TrimSpace(m.agentName) != "" {
				agentName = strings.TrimSpace(m.agentName)
			}
			if !m.startedAt.IsZero() {
				startedAt = m.startedAt
			}
		}
	}
	bg := as.rememberRunMetadataLocked(
		runID,
		taskID,
		agentID,
		agentName,
		as.currentCwd,
		as.conversationID,
		prompt,
		attachments,
		startedAt,
	)
	if bg != nil {
		if wt := strings.TrimSpace(as.activeWorktreePath); wt != "" {
			bg.worktreePath = wt
			bg.worktreeBranch = strings.TrimSpace(as.activeWorktreeBranch)
		}
		if bg.conversationID != "" {
			as.upsertRecentSessionFromActivityLocked(bg.agentID, bg.cwd, bg.conversationID, bg.prompt, time.Now().Unix())
		}
	}
	as.discardRunLocked(runID)
	if taskID != "" && taskID != runID {
		as.discardRunLocked(taskID)
	}
	if m := as.findMessageByRunLocked(runID); m != nil {
		m.streaming = false
		m.activePhase = ""
	}
	as.activeRunID = ""
	ck.activeTaskID = ""
	as.statusBanner = ""
	as.stopElapsedTickerLocked()
}

func (as *sessionAgentState) observeDetachedRunEventLocked(
	taskID, runID, worktreePath, worktreeBranch string,
	ev *protocol.AgentStreamEvent,
) bool {
	if as == nil || ev == nil {
		return false
	}
	bg := as.findBackgroundRunLocked(runID, taskID)
	if bg == nil {
		return false
	}
	if tid := strings.TrimSpace(taskID); tid != "" && bg.taskID == "" {
		bg.taskID = tid
	}
	if wt := strings.TrimSpace(worktreePath); wt != "" {
		bg.worktreePath = wt
		bg.worktreeBranch = strings.TrimSpace(worktreeBranch)
	}
	uiDirty := false
	if cid := strings.TrimSpace(ev.ConversationID); cid != "" {
		if bg.conversationID != cid {
			bg.conversationID = cid
			uiDirty = true
		}
		ck := as.ensureCockpitLocked()
		for i := range ck.tasks {
			if (bg.runID != "" && ck.tasks[i].RunID == bg.runID) ||
				(bg.taskID != "" && ck.tasks[i].TaskID == bg.taskID) {
				if strings.TrimSpace(ck.tasks[i].ConversationID) == "" {
					ck.tasks[i].ConversationID = cid
					uiDirty = true
				}
			}
		}
		if as.upsertRecentSessionFromActivityLocked(bg.agentID, bg.cwd, cid, bg.prompt, time.Now().Unix()) {
			uiDirty = true
		}
	}
	if ev.Kind == protocol.AgentEventTurnDone || ev.Kind == protocol.AgentEventError {
		wasFinished := bg.finished
		bg.finished = true
		cancelled := ev.Kind == protocol.AgentEventTurnDone && strings.EqualFold(strings.TrimSpace(ev.Status), "cancelled")
		if !wasFinished && !cancelled {
			cid := nonEmptyString(strings.TrimSpace(ev.ConversationID), strings.TrimSpace(bg.conversationID))
			if cid != "" && cid != strings.TrimSpace(as.conversationID) {
				as.markConversationUnreadDoneLocked(cid)
				uiDirty = true
			}
		}
	}
	return uiDirty
}

func (as *sessionAgentState) upsertRecentSessionFromActivityLocked(
	agentID, cwd, convID, title string,
	updatedAt int64,
) bool {
	if as == nil {
		return false
	}
	cid := strings.TrimSpace(convID)
	if cid == "" {
		return false
	}
	aid := strings.TrimSpace(agentID)
	cleanCwd := strings.TrimSpace(cwd)
	cleanTitle := deriveAgentHistoryTitle(title)
	if updatedAt <= 0 {
		updatedAt = time.Now().Unix()
	}
	for i := range as.recentSessions {
		cur := &as.recentSessions[i]
		if strings.TrimSpace(cur.ConversationID) != cid {
			continue
		}
		if aid != "" && strings.TrimSpace(cur.AgentID) != "" && !strings.EqualFold(strings.TrimSpace(cur.AgentID), aid) {
			continue
		}
		changed := false
		if strings.TrimSpace(cur.AgentID) == "" && aid != "" {
			cur.AgentID = aid
			changed = true
		}
		if strings.TrimSpace(cur.Cwd) == "" && cleanCwd != "" {
			cur.Cwd = cleanCwd
			changed = true
		}
		curTitle := strings.TrimSpace(cur.Title)
		if cleanTitle != "" && (curTitle == "" || curTitle == cid || strings.EqualFold(curTitle, "Agent task")) {
			cur.Title = cleanTitle
			changed = true
		}
		if updatedAt > cur.UpdatedAt {
			cur.UpdatedAt = updatedAt
			changed = true
		}
		return changed
	}
	as.recentSessions = append([]protocol.AgentHistoryItem{{
		AgentID:        aid,
		Cwd:            cleanCwd,
		ConversationID: cid,
		Title:          cleanTitle,
		UpdatedAt:      updatedAt,
		Source:         "deskpeer",
		Origin:         "client",
	}}, as.recentSessions...)
	return true
}

func (as *sessionAgentState) upsertRecentSessionFromTaskLocked(t protocol.AgentTaskSummary) bool {
	if as == nil {
		return false
	}
	if strings.TrimSpace(t.DispatchID) != "" || strings.EqualFold(strings.TrimSpace(t.CrewRole), "worker") {
		return false
	}
	bg := as.findBackgroundRunLocked(t.RunID, t.TaskID)
	if bg != nil {
		if cid := strings.TrimSpace(t.ConversationID); cid != "" {
			bg.conversationID = cid
		}
		if !isActiveAgentTaskStatus(t.Status) {
			bg.finished = true
		}
	}
	cid := strings.TrimSpace(t.ConversationID)
	if cid == "" {
		return false
	}
	agentID := strings.TrimSpace(t.AgentID)
	cwd := strings.TrimSpace(t.Cwd)
	title := cleanTaskPromptTitle(t.Title)
	if bg != nil {
		if agentID == "" {
			agentID = bg.agentID
		}
		if cwd == "" {
			cwd = bg.cwd
		}
		if strings.TrimSpace(bg.prompt) != "" {
			title = bg.prompt
		}
	}
	return as.upsertRecentSessionFromActivityLocked(agentID, cwd, cid, title, t.UpdatedAt)
}

func (as *sessionAgentState) syncActiveConversationsIntoRecentSessionsLocked() {
	if as == nil {
		return
	}
	ck := as.ensureCockpitLocked()
	for _, t := range ck.tasks {
		as.upsertRecentSessionFromTaskLocked(t)
	}
	for _, rid := range as.backgroundOrder {
		bg := as.backgroundRuns[rid]
		if bg == nil || bg.finished || strings.TrimSpace(bg.conversationID) == "" {
			continue
		}
		as.upsertRecentSessionFromActivityLocked(bg.agentID, bg.cwd, bg.conversationID, bg.prompt, 0)
	}
}
