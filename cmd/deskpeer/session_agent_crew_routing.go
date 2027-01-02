package main

import (
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func crewMatchesWorkspace(crewCwd, currentCwd string) bool {
	c := strings.TrimSpace(crewCwd)
	cur := strings.TrimSpace(currentCwd)
	if c == "" || cur == "" {
		return true
	}
	if uibridge.PathsMatchOrSubdir(c, cur) {
		return true
	}
	if (strings.Contains(cur, ".deskpeer-worktrees") || strings.Contains(cur, "deskpeer-wt")) &&
		uibridge.PathsMatchOrSubdir(cur, c) {
		return true
	}
	return false
}

func crewMatchesContext(c protocol.AgentCrewRunSummary, currentCwd, conversationID string) bool {
	if !crewMatchesWorkspace(c.Cwd, currentCwd) {
		return false
	}
	conv := strings.TrimSpace(conversationID)
	cConv := strings.TrimSpace(c.ConversationID)
	if conv != "" && cConv != "" && conv != cConv {
		return false
	}
	return true
}

func pickCrewIDForContextLocked(cr *agentCrewState, currentCwd, conversationID string) string {
	if cr == nil || len(cr.crews) == 0 {
		return ""
	}
	conv := strings.TrimSpace(conversationID)
	if conv != "" {
		for i := len(cr.crews) - 1; i >= 0; i-- {
			c := cr.crews[i]
			if !uibridge.IsCrewTerminalStatus(c.Status) &&
				strings.TrimSpace(c.ConversationID) == conv &&
				crewMatchesWorkspace(c.Cwd, currentCwd) {
				return strings.TrimSpace(c.CrewID)
			}
		}
	}
	for i := len(cr.crews) - 1; i >= 0; i-- {
		c := cr.crews[i]
		if !uibridge.IsCrewTerminalStatus(c.Status) && crewMatchesContext(c, currentCwd, conv) {
			return strings.TrimSpace(c.CrewID)
		}
	}
	return ""
}

func sanitizeCrewTargetsLocked(cr *agentCrewState) {
	if cr == nil {
		return
	}
	if cr.steerDispatchID != "" {
		valid := false
		if idx := findCrewIndexLocked(cr, cr.activeCrewID); idx >= 0 &&
			!uibridge.IsCrewTerminalStatus(cr.crews[idx].Status) {
			for _, w := range cr.crews[idx].Workers {
				if w.DispatchID == cr.steerDispatchID &&
					!strings.EqualFold(strings.TrimSpace(w.Lifecycle), protocol.AgentCrewWorkerLifecycleExited) {
					valid = true
					break
				}
			}
		}
		if !valid {
			cr.steerDispatchID = ""
		}
	}
	if cr.inspectingDispatchID != "" {
		valid := false
		targetCrewID := nonEmptyString(cr.inspectingCrewID, cr.activeCrewID)
		if idx := findCrewIndexLocked(cr, targetCrewID); idx >= 0 {
			for _, w := range cr.crews[idx].Workers {
				if w.DispatchID == cr.inspectingDispatchID {
					valid = true
					break
				}
			}
		}
		if !valid {
			cr.inspectingCrewID = ""
			cr.inspectingDispatchID = ""
		}
	}
}

func (as *sessionAgentState) resetCrewNavigationLocked(suppressBlankNewChat bool) {
	if as == nil {
		return
	}
	cr := as.ensureCrewLocked()
	cr.inspectingCrewID = ""
	cr.inspectingDispatchID = ""
	cr.steerDispatchID = ""
	if suppressBlankNewChat {
		cr.suppressAutoCrew = true
		cr.activeCrewID = ""
		return
	}
	cr.suppressAutoCrew = false
	cr.activeCrewID = pickCrewIDForContextLocked(cr, as.currentCwd, as.conversationID)
}

func (as *sessionAgentState) isCrewWorkerTaskLocked(taskID string, task *protocol.AgentTaskSummary) bool {
	tid := strings.TrimSpace(taskID)
	if tid == "" {
		return false
	}
	if task != nil && (strings.EqualFold(strings.TrimSpace(task.CrewRole), "worker") ||
		strings.TrimSpace(task.DispatchID) != "") {
		return true
	}
	if as == nil || as.crew == nil {
		return false
	}
	for _, c := range as.crew.crews {
		for _, w := range c.Workers {
			if strings.TrimSpace(w.BackgroundTaskID) == tid || strings.TrimSpace(w.TaskID) == tid {
				return true
			}
		}
	}
	return false
}

func hasLiveCrewWorker(workers []protocol.AgentCrewWorker, dispatchID string) bool {
	for _, w := range workers {
		if w.DispatchID == dispatchID &&
			!strings.EqualFold(strings.TrimSpace(w.Lifecycle), protocol.AgentCrewWorkerLifecycleExited) {
			return true
		}
	}
	return false
}

func resolveRunningCrewForPromptLocked(as *sessionAgentState, cr *agentCrewState) *protocol.AgentCrewRunSummary {
	if as == nil || cr == nil {
		return nil
	}
	reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
	idx := findCrewIndexLocked(cr, cr.activeCrewID)
	if idx < 0 {
		return nil
	}
	c := &cr.crews[idx]
	if strings.TrimSpace(c.CrewID) == "" ||
		uibridge.IsCrewTerminalStatus(c.Status) ||
		!crewMatchesContext(*c, as.currentCwd, as.conversationID) {
		return nil
	}
	return c
}

func (cs *controllerSession) routeAgentCrewWorkerSteerLocked(
	as *sessionAgentState,
	crewID, steerID, effPrompt string,
	usePendingComposer bool,
) bool {
	if effPrompt == "" {
		as.mu.Unlock()
		return false
	}
	sendFn := as.sendFn
	as.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:       protocol.AgentMsgCrewSend,
		RequestID:  protocol.NewID(),
		CrewID:     crewID,
		DispatchID: steerID,
		Prompt:     effPrompt,
		Interrupt:  true,
	}
	wire, err := cs.validateAgentMsgWire(msg, sendFn)
	if err != nil {
		as.mu.Lock()
		as.errText = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}

	var sendErr error
	if sendFn != nil {
		sendErr = sendFn(msg)
	} else {
		sendErr = cs.channels.Agent.SendText(string(wire))
	}
	as.mu.Lock()
	if sendErr != nil {
		as.errText = sendErr.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	cr := as.ensureCrewLocked()
	if cr.steerDispatchID == steerID {
		cr.steerDispatchID = ""
	}
	delete(cr.steerDrafts, steerID)
	if usePendingComposer {
		as.draft = ""
	}
	ck := as.ensureCockpitLocked()
	ck.slashMenuOpen = false
	ck.atMenuOpen = false
	cr.poolOpen = false
	as.modelPickerOpen = false
	as.modelQuery = ""
	as.effortPickerOpen = false
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	return true
}

func (cs *controllerSession) routeAgentCrewFollowUpLocked(
	as *sessionAgentState,
	crewID, effPrompt string,
	readyIDs []string,
	readyStates []uibridge.AgentAttachmentState,
	usePendingComposer bool,
) bool {
	wirePrompt := effPrompt
	if wirePrompt == "" && len(readyStates) > 0 {
		wirePrompt = "📎 " + readyStates[0].Name
	}
	sendFn := as.sendFn
	as.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:          protocol.AgentMsgCrewSend,
		RequestID:     protocol.NewID(),
		CrewID:        crewID,
		Prompt:        wirePrompt,
		AttachmentIDs: readyIDs,
	}
	wire, err := cs.validateAgentMsgWire(msg, sendFn)
	if err != nil {
		as.mu.Lock()
		as.errText = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}

	as.mu.Lock()
	savedDraft := as.draft
	savedPending := as.pendingAttachments
	if usePendingComposer {
		as.draft = ""
		as.pendingAttachments = nil
	}
	ck := as.ensureCockpitLocked()
	ck.slashMenuOpen = false
	ck.atMenuOpen = false
	cr := as.ensureCrewLocked()
	cr.poolOpen = false
	as.modelPickerOpen = false
	as.modelQuery = ""
	as.effortPickerOpen = false
	as.errText = ""
	as.msgSeq++
	uMsgID := fmt.Sprintf("u-%d", as.msgSeq)
	as.messages = append(as.messages, &agentChatMessage{
		id:          uMsgID,
		role:        "user",
		text:        effPrompt,
		attachments: readyStates,
	})
	as.chatScrollSeq++
	as.chatForceScrollBottom = true
	as.mu.Unlock()

	var sendErr error
	if sendFn != nil {
		sendErr = sendFn(msg)
	} else {
		sendErr = cs.channels.Agent.SendText(string(wire))
	}
	if sendErr != nil {
		as.mu.Lock()
		for i := len(as.messages) - 1; i >= 0; i-- {
			if as.messages[i] != nil && as.messages[i].id == uMsgID {
				as.messages = append(as.messages[:i], as.messages[i+1:]...)
				break
			}
		}
		if usePendingComposer {
			if as.draft == "" {
				as.draft = savedDraft
			}
			if len(as.pendingAttachments) == 0 {
				as.pendingAttachments = savedPending
			}
		}
		as.errText = sendErr.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	cs.updateSessionUI(func() {})
	return true
}

func (as *sessionAgentState) rollbackFailedCrewStartLocked(
	runID, savedDraft string,
	savedPending []*agentPendingAttachment,
	usePendingComposer bool,
	sendErr error,
) {
	as.markBackgroundRunFinishedLocked(runID)
	delete(as.backgroundRuns, runID)
	as.discardRunLocked(runID)
	if as.activeRunID == runID {
		as.activeRunID = ""
		as.stopElapsedTickerLocked()
	}
	if ck := as.ensureCockpitLocked(); ck.activeTaskID == runID {
		ck.activeTaskID = ""
	}
	filtered := as.messages[:0]
	for _, m := range as.messages {
		if m != nil && m.runID == runID {
			continue
		}
		filtered = append(filtered, m)
	}
	as.messages = filtered
	if usePendingComposer {
		if as.draft == "" {
			as.draft = savedDraft
		}
		if len(as.pendingAttachments) == 0 {
			as.pendingAttachments = savedPending
		}
	}
	as.statusBanner = ""
	if sendErr != nil {
		as.errText = sendErr.Error()
	}
	_ = time.Now
}
