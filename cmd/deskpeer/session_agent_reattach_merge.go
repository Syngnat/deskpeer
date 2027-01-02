package main

import (
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (as *sessionAgentState) lookupOrSynthesizeHistoryItemLocked(targetAgent, convID string) (protocol.AgentHistoryItem, bool) {
	cid := strings.TrimSpace(convID)
	wantAgent := strings.TrimSpace(targetAgent)
	if as == nil || cid == "" {
		return protocol.AgentHistoryItem{}, false
	}
	for _, h := range as.recentSessions {
		if h.ConversationID != cid {
			continue
		}
		if wantAgent != "" && h.AgentID != "" && !strings.EqualFold(h.AgentID, wantAgent) {
			continue
		}
		return h, true
	}
	task, bg := as.findActiveTaskForConversationLocked(wantAgent, cid)
	if task == nil && bg == nil {
		for i := range as.ensureCockpitLocked().tasks {
			t := as.cockpit.tasks[i]
			if strings.TrimSpace(t.ConversationID) == cid &&
				(wantAgent == "" || t.AgentID == "" || strings.EqualFold(t.AgentID, wantAgent)) {
				task = &t
				break
			}
		}
	}
	if task == nil && bg == nil {
		return protocol.AgentHistoryItem{}, false
	}
	var aid, cwd, title string
	var updatedAt int64
	if task != nil {
		aid = strings.TrimSpace(task.AgentID)
		cwd = strings.TrimSpace(task.Cwd)
		title = cleanTaskPromptTitle(task.Title)
		updatedAt = task.UpdatedAt
	}
	if bg != nil {
		if aid == "" {
			aid = bg.agentID
		}
		if cwd == "" {
			cwd = bg.cwd
		}
		if strings.TrimSpace(bg.prompt) != "" {
			title = bg.prompt
		}
	}
	as.upsertRecentSessionFromActivityLocked(aid, cwd, cid, title, updatedAt)
	return protocol.AgentHistoryItem{
		AgentID:        aid,
		Cwd:            cwd,
		ConversationID: cid,
		Title:          deriveAgentHistoryTitle(title),
		UpdatedAt:      updatedAt,
		Source:         "deskpeer",
		Origin:         "client",
	}, true
}

func (as *sessionAgentState) findActiveTaskForConversationLocked(
	agentID, convID string,
) (*protocol.AgentTaskSummary, *agentDetachedRun) {
	cid := strings.TrimSpace(convID)
	wantAgent := strings.TrimSpace(agentID)
	if as == nil || cid == "" {
		return nil, nil
	}
	ck := as.ensureCockpitLocked()
	for i := range ck.tasks {
		t := ck.tasks[i]
		if strings.TrimSpace(t.ConversationID) != cid {
			continue
		}
		if wantAgent != "" && strings.TrimSpace(t.AgentID) != "" && !strings.EqualFold(strings.TrimSpace(t.AgentID), wantAgent) {
			continue
		}
		if !isActiveAgentTaskStatus(t.Status) {
			continue
		}
		cp := t
		return &cp, as.findBackgroundRunLocked(t.RunID, t.TaskID)
	}
	for i := len(as.backgroundOrder) - 1; i >= 0; i-- {
		bg := as.backgroundRuns[as.backgroundOrder[i]]
		if bg == nil || bg.finished || strings.TrimSpace(bg.conversationID) != cid {
			continue
		}
		if wantAgent != "" && strings.TrimSpace(bg.agentID) != "" && !strings.EqualFold(strings.TrimSpace(bg.agentID), wantAgent) {
			continue
		}
		terminalInTasks := false
		for j := range ck.tasks {
			tk := ck.tasks[j]
			if (bg.runID != "" && tk.RunID == bg.runID) || (bg.taskID != "" && tk.TaskID == bg.taskID) {
				if !isActiveAgentTaskStatus(tk.Status) {
					terminalInTasks = true
					bg.finished = true
				}
				break
			}
		}
		if !terminalInTasks {
			return nil, bg
		}
	}
	return nil, nil
}

func (as *sessionAgentState) resolveRunPromptAndAttachmentsLocked(
	runID, taskID string,
	task *protocol.AgentTaskSummary,
) (prompt string, attachments []uibridge.AgentAttachmentState, fromTruncatedTitle bool) {
	bg := as.findBackgroundRunLocked(runID, taskID)
	if bg != nil {
		if strings.TrimSpace(bg.prompt) != "" {
			prompt = bg.prompt
		}
		if len(bg.attachments) > 0 {
			attachments = append([]uibridge.AgentAttachmentState(nil), bg.attachments...)
		}
	}
	if prompt == "" && task != nil {
		if title := cleanTaskPromptTitle(task.Title); title != "" {
			prompt = title
			fromTruncatedTitle = strings.HasSuffix(title, "...")
		}
	}
	if prompt == "" && as != nil && as.cockpit != nil {
		for i := range as.cockpit.tasks {
			tk := as.cockpit.tasks[i]
			if (runID != "" && tk.RunID == runID) || (taskID != "" && tk.TaskID == taskID) {
				if title := cleanTaskPromptTitle(tk.Title); title != "" {
					prompt = title
					fromTruncatedTitle = strings.HasSuffix(title, "...")
				}
				break
			}
		}
	}
	return prompt, attachments, fromTruncatedTitle
}

func (cs *controllerSession) prepareReattachForConversationLocked(
	as *sessionAgentState,
	agentID, convID string,
) string {
	task, bg := as.findActiveTaskForConversationLocked(agentID, convID)
	if task == nil && bg == nil {
		return ""
	}
	var runID, taskID string
	var startedAt time.Time
	if task != nil {
		runID = strings.TrimSpace(task.RunID)
		taskID = strings.TrimSpace(task.TaskID)
		if task.CreatedAt > 0 {
			startedAt = time.Unix(task.CreatedAt, 0)
		}
	}
	if bg != nil {
		if runID == "" {
			runID = strings.TrimSpace(bg.runID)
		}
		if taskID == "" {
			taskID = strings.TrimSpace(bg.taskID)
		}
		if !bg.startedAt.IsZero() {
			startedAt = bg.startedAt
		}
		if strings.TrimSpace(bg.worktreePath) != "" {
			as.activeWorktreePath = strings.TrimSpace(bg.worktreePath)
			as.activeWorktreeBranch = strings.TrimSpace(bg.worktreeBranch)
		}
	}
	if runID == "" {
		runID = taskID
	}
	if taskID == "" {
		taskID = runID
	}
	if runID == "" {
		return ""
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	ck := as.ensureCockpitLocked()
	delete(as.discardedRuns, runID)
	delete(as.discardedRuns, taskID)
	delete(ck.taskSeqs, taskID)
	as.activeRunID = runID
	ck.activeTaskID = taskID
	as.statusBanner = ""

	prompt, attachments, _ := as.resolveRunPromptAndAttachmentsLocked(runID, taskID, task)
	if prompt != "" || len(attachments) > 0 {
		as.msgSeq++
		as.messages = append(as.messages, &agentChatMessage{
			id:          fmt.Sprintf("u-%d", as.msgSeq),
			runID:       runID,
			role:        "user",
			text:        prompt,
			attachments: attachments,
		})
	}
	effAgentID, effAgentName := as.currentAgentIdentityLocked()
	as.msgSeq++
	aMsg := &agentChatMessage{
		id:             fmt.Sprintf("a-%d", as.msgSeq),
		runID:          runID,
		role:           "assistant",
		agentID:        effAgentID,
		agentName:      effAgentName,
		toolsExpanded:  true,
		streaming:      true,
		activePhase:    "starting",
		startedAt:      startedAt,
		awaitingReplay: true,
	}
	if task != nil {
		if task.PendingApproval != nil {
			upsertMessageApprovalLocked(aMsg, approvalStateFromProtocol(taskID, runID, task.PendingApproval))
		}
		if task.PendingQuestion != nil {
			upsertMessageQuestionLocked(aMsg, questionStateFromProtocol(taskID, runID, task.PendingQuestion))
		}
	}
	as.messages = append(as.messages, aMsg)
	as.chatScrollSeq++
	as.chatForceScrollBottom = true
	cs.startAgentElapsedTickerLocked(as)
	return taskID
}

func (m *agentChatMessage) resetForAuthoritativeReplayLocked() {
	if m == nil {
		return
	}
	m.text = ""
	m.thinking = ""
	m.tools = nil
	m.blocks = nil
	m.needTextBreak = false
	m.approval = nil
	m.approvals = nil
	m.questions = nil
	m.artifacts = nil
	m.lastAppliedSeq = 0
	m.awaitingReplay = false
}

func trimHistoryMessagesForActiveRunLocked(
	raw []protocol.AgentHistoryMessage,
	historyInProgress bool,
	activePrompt string,
	aActive *agentChatMessage,
) []protocol.AgentHistoryMessage {
	if len(raw) == 0 {
		return nil
	}
	out := raw
	last := out[len(out)-1]
	lastIsUser := strings.EqualFold(strings.TrimSpace(last.Role), "user")
	if !lastIsUser {
		partialFlush := last.InProgress || historyInProgress
		if !partialFlush && len(out) >= 2 && activePrompt != "" && aActive != nil {
			prev := out[len(out)-2]
			if strings.EqualFold(strings.TrimSpace(prev.Role), "user") &&
				promptsMatchForActiveTurn(prev.Text, activePrompt) {
				lastTxt := strings.TrimSpace(last.Text)
				liveTxt := strings.TrimSpace(aActive.text)
				if lastTxt == "" || (liveTxt != "" && strings.HasPrefix(liveTxt, lastTxt)) {
					partialFlush = true
				}
			}
		}
		if partialFlush {
			out = out[:len(out)-1]
		}
	}
	return out
}

func (as *sessionAgentState) mergeRestoredHistoryWithActiveRunLocked(
	restored []*agentChatMessage,
	activeTail []*agentChatMessage,
) []*agentChatMessage {
	runID := strings.TrimSpace(as.activeRunID)
	if runID == "" {
		return restored
	}
	taskID := ""
	if as.cockpit != nil {
		taskID = strings.TrimSpace(as.cockpit.activeTaskID)
	}
	activePrompt, attachments, fromTruncatedTitle := as.resolveRunPromptAndAttachmentsLocked(runID, taskID, nil)

	var uActive, aActive *agentChatMessage
	for _, m := range activeTail {
		if m == nil {
			continue
		}
		if m.role == "user" && uActive == nil {
			uActive = m
		} else if m.role == "assistant" {
			aActive = m
		}
	}
	if uActive != nil && strings.TrimSpace(uActive.text) != "" {
		activePrompt = uActive.text
	}

	if len(restored) > 0 && restored[len(restored)-1] != nil && restored[len(restored)-1].role == "user" {
		trailingUser := restored[len(restored)-1]
		if uActive != nil {
			if activePrompt == "" || promptsMatchForActiveTurn(trailingUser.text, uActive.text) {
				if strings.TrimSpace(uActive.text) == "" ||
					(fromTruncatedTitle && len(trailingUser.text) > len(uActive.text)) {
					uActive.text = trailingUser.text
				}
				restored = restored[:len(restored)-1]
			}
		} else if activePrompt == "" || promptsMatchForActiveTurn(trailingUser.text, activePrompt) {
			trailingUser.runID = runID
			if len(trailingUser.attachments) == 0 && len(attachments) > 0 {
				trailingUser.attachments = attachments
			}
			uActive = trailingUser
			restored = restored[:len(restored)-1]
		}
	}

	if uActive == nil && (activePrompt != "" || len(attachments) > 0) {
		as.msgSeq++
		uActive = &agentChatMessage{
			id:          fmt.Sprintf("u-%d", as.msgSeq),
			runID:       runID,
			role:        "user",
			text:        activePrompt,
			attachments: attachments,
		}
	}
	if aActive == nil {
		effAgentID, effAgentName := as.currentAgentIdentityLocked()
		startedAt := time.Now()
		if bg := as.findBackgroundRunLocked(runID, taskID); bg != nil && !bg.startedAt.IsZero() {
			startedAt = bg.startedAt
		}
		as.msgSeq++
		aActive = &agentChatMessage{
			id:            fmt.Sprintf("a-%d", as.msgSeq),
			runID:         runID,
			role:          "assistant",
			agentID:       effAgentID,
			agentName:     effAgentName,
			toolsExpanded: true,
			streaming:     true,
			activePhase:   "starting",
			startedAt:     startedAt,
		}
	}

	out := make([]*agentChatMessage, 0, len(restored)+2)
	out = append(out, restored...)
	if uActive != nil {
		out = append(out, uActive)
	}
	out = append(out, aActive)
	return out
}

func (cs *controllerSession) reconcileSubscribedTaskBubblesLocked(
	as *sessionAgentState,
	task protocol.AgentTaskSummary,
) {
	taskID := strings.TrimSpace(task.TaskID)
	runID := nonEmptyString(strings.TrimSpace(task.RunID), taskID)
	if runID == "" {
		return
	}
	isActive := isActiveAgentTaskStatus(task.Status)
	bg := as.findBackgroundRunLocked(runID, taskID)
	if bg != nil && strings.TrimSpace(bg.worktreePath) != "" && strings.TrimSpace(as.activeWorktreePath) == "" {
		as.activeWorktreePath = strings.TrimSpace(bg.worktreePath)
		as.activeWorktreeBranch = strings.TrimSpace(bg.worktreeBranch)
	}
	prompt, attachments, fromTruncatedTitle := as.resolveRunPromptAndAttachmentsLocked(runID, taskID, &task)

	var uExisting *agentChatMessage
	aIdx := -1
	for i, m := range as.messages {
		if m == nil {
			continue
		}
		if m.role == "user" && m.runID == runID {
			uExisting = m
		}
		if m.role == "assistant" && (m.runID == runID || (taskID != "" && m.runID == taskID)) {
			aIdx = i
		}
	}

	if aIdx >= 0 {
		aMsg := as.messages[aIdx]
		aMsg.runID = runID
		if aMsg.awaitingReplay {
			aMsg.resetForAuthoritativeReplayLocked()
		}
		if isActive {
			aMsg.streaming = true
			aMsg.cancelled = false
			aMsg.errorText = ""
			if aMsg.startedAt.IsZero() {
				if bg != nil && !bg.startedAt.IsZero() {
					aMsg.startedAt = bg.startedAt
				} else if task.CreatedAt > 0 {
					aMsg.startedAt = time.Unix(task.CreatedAt, 0)
				} else {
					aMsg.startedAt = time.Now()
				}
			}
		}
		if uExisting == nil && (prompt != "" || len(attachments) > 0) {
			hasAdjacentUser := aIdx > 0 && as.messages[aIdx-1] != nil && as.messages[aIdx-1].role == "user" &&
				(prompt == "" || promptsMatchForActiveTurn(as.messages[aIdx-1].text, prompt))
			if hasAdjacentUser {
				prevU := as.messages[aIdx-1]
				prevU.runID = runID
				if fromTruncatedTitle && len(prevU.text) > len(prompt) {
					// Keep full disk text.
				} else if bg != nil && strings.TrimSpace(bg.prompt) != "" {
					prevU.text = bg.prompt
				}
				if len(prevU.attachments) == 0 && len(attachments) > 0 {
					prevU.attachments = attachments
				}
			} else {
				as.msgSeq++
				uMsg := &agentChatMessage{
					id:          fmt.Sprintf("u-%d", as.msgSeq),
					runID:       runID,
					role:        "user",
					text:        prompt,
					attachments: attachments,
				}
				next := make([]*agentChatMessage, 0, len(as.messages)+1)
				next = append(next, as.messages[:aIdx]...)
				next = append(next, uMsg)
				next = append(next, as.messages[aIdx:]...)
				as.messages = next
			}
		}
		return
	}

	if len(as.messages) > 0 && as.messages[len(as.messages)-1] != nil && as.messages[len(as.messages)-1].role == "user" {
		lastU := as.messages[len(as.messages)-1]
		if prompt == "" || promptsMatchForActiveTurn(lastU.text, prompt) {
			lastU.runID = runID
			if bg != nil && strings.TrimSpace(bg.prompt) != "" {
				lastU.text = bg.prompt
			}
			if len(lastU.attachments) == 0 && len(attachments) > 0 {
				lastU.attachments = attachments
			}
			uExisting = lastU
		}
	}
	if uExisting == nil && (prompt != "" || len(attachments) > 0) {
		as.msgSeq++
		as.messages = append(as.messages, &agentChatMessage{
			id:          fmt.Sprintf("u-%d", as.msgSeq),
			runID:       runID,
			role:        "user",
			text:        prompt,
			attachments: attachments,
		})
	}
	if isActive {
		aMsg := as.ensureAssistantMessageLocked(runID)
		if bg != nil && !bg.startedAt.IsZero() {
			aMsg.startedAt = bg.startedAt
		} else if task.CreatedAt > 0 {
			aMsg.startedAt = time.Unix(task.CreatedAt, 0)
		}
	}
}
