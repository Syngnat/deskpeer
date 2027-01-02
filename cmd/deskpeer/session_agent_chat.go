package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) handleAgentStreamEvent(runID string, ev *protocol.AgentStreamEvent) {
	cs.handleAgentStreamEventWithMeta("", runID, 0, ev)
}

func (cs *controllerSession) handleAgentStreamEventMsg(msg protocol.AgentMessage) {
	cs.handleAgentStreamEventWithWorktree(msg.TaskID, msg.RunID, msg.Seq, msg.WorktreePath, msg.Branch, msg.Event)
}

func (cs *controllerSession) handleAgentStreamEventWithMeta(taskID, runID string, msgSeq int64, ev *protocol.AgentStreamEvent) {
	cs.handleAgentStreamEventWithWorktree(taskID, runID, msgSeq, "", "", ev)
}

func (cs *controllerSession) handleAgentStreamEventWithWorktree(
	taskID, runID string,
	msgSeq int64,
	worktreePath, worktreeBranch string,
	ev *protocol.AgentStreamEvent,
) {
	as := cs.ensureAgentState()
	if as == nil || ev == nil {
		return
	}
	as.ready.Store(true)
	throttle := false
	requestHistory := false
	persistLastSession := false
	trimmedRunID := strings.TrimSpace(runID)
	trimmedTaskID := strings.TrimSpace(taskID)

	as.mu.Lock()
	if arenaMatched, refreshWT := cs.handleArenaStreamEventLocked(as, trimmedRunID, ev); arenaMatched {
		as.mu.Unlock()
		if refreshWT {
			cs.requestAgentWorktrees()
			cs.refreshAgentTasks()
		}
		cs.updateSessionUI(func() {})
		return
	}
	if as.shouldIsolateStreamEventLocked(trimmedTaskID, trimmedRunID) {
		uiDirty := as.observeDetachedRunEventLocked(trimmedTaskID, trimmedRunID, worktreePath, worktreeBranch, ev)
		as.mu.Unlock()
		if uiDirty {
			cs.updateSessionUI(func() {})
		}
		return
	}
	if wt := strings.TrimSpace(worktreePath); wt != "" &&
		(trimmedRunID == "" || as.activeRunID == "" || trimmedRunID == as.activeRunID) {
		as.activeWorktreePath = wt
		as.activeWorktreeBranch = strings.TrimSpace(worktreeBranch)
	}
	if as.activeRunID == "" && trimmedRunID != "" &&
		ev.Kind != protocol.AgentEventTurnDone && ev.Kind != protocol.AgentEventError &&
		as.isActiveCrewCoordinatorEventLocked(trimmedTaskID, trimmedRunID) {
		as.activeRunID = trimmedRunID
		cs.startAgentElapsedTickerLocked(as)
	}
	msg := as.ensureAssistantMessageLocked(trimmedRunID)
	ck := as.ensureCockpitLocked()
	seq := ev.Seq
	if seq == 0 {
		seq = msgSeq
	}
	if seq > 0 && msg.lastAppliedSeq > 0 && seq <= msg.lastAppliedSeq {
		as.mu.Unlock()
		return
	}
	if seq > 0 {
		msg.lastAppliedSeq = seq
	}
	tid := nonEmptyString(trimmedTaskID, nonEmptyString(ck.activeTaskID, trimmedRunID))
	if seq > 0 && tid != "" && seq > ck.taskSeqs[tid] {
		ck.taskSeqs[tid] = seq
	}
	switch ev.Kind {
	case protocol.AgentEventSessionInit:
		if cid := strings.TrimSpace(ev.ConversationID); cid != "" {
			as.conversationID = cid
			as.clearConversationUnreadDoneLocked(cid)
			persistLastSession = true
			var prompt string
			if bg := as.findBackgroundRunLocked(trimmedRunID, tid); bg != nil {
				bg.conversationID = cid
				prompt = bg.prompt
			}
			as.upsertRecentSessionFromActivityLocked(msg.agentID, as.currentCwd, cid, prompt, time.Now().Unix())
		}
		if strings.TrimSpace(ev.Model) != "" {
			msg.model = strings.TrimSpace(ev.Model)
		}
		if st := strings.TrimSpace(ev.Status); st != "" {
			msg.statusText = uibridge.LocalizeAgentStatus(st, tr)
		}
	case protocol.AgentEventThinkingDelta:
		appendAssistantThinkingLocked(msg, ev.Text)
		msg.activePhase = "thinking"
		clearTransientAgentStatusLocked(msg)
		as.chatScrollSeq++
		throttle = true
	case protocol.AgentEventTextDelta:
		appendAssistantTextLocked(msg, ev.Text)
		msg.activePhase = "text"
		clearTransientAgentStatusLocked(msg)
		as.chatScrollSeq++
		throttle = true
	case protocol.AgentEventToolStart:
		tc := findOrAddToolLocked(msg, ev.ToolID, ev.ToolName)
		if strings.TrimSpace(ev.ToolSummary) != "" {
			tc.summary = strings.TrimSpace(ev.ToolSummary)
		}
		tc.status = "running"
		msg.activePhase = "tool"
		if !msg.toolsUserToggled {
			msg.toolsExpanded = true
		}
		clearTransientAgentStatusLocked(msg)
		as.chatScrollSeq++
	case protocol.AgentEventToolUpdate:
		tc := findOrAddToolLocked(msg, ev.ToolID, ev.ToolName)
		if strings.TrimSpace(ev.ToolSummary) != "" {
			tc.summary = strings.TrimSpace(ev.ToolSummary)
		}
		if ev.ToolOutput != "" {
			tc.output = appendBoundedText(tc.output, ev.ToolOutput, maxAgentToolOutputBytes)
		}
		msg.activePhase = "tool"
		if !msg.toolsUserToggled {
			msg.toolsExpanded = true
		}
		as.chatScrollSeq++
		throttle = true
	case protocol.AgentEventToolEnd:
		tc := findOrAddToolLocked(msg, ev.ToolID, ev.ToolName)
		if strings.TrimSpace(ev.ToolSummary) != "" {
			tc.summary = strings.TrimSpace(ev.ToolSummary)
		}
		if ev.ToolOutput != "" {
			tc.output = appendBoundedText(tc.output, ev.ToolOutput, maxAgentToolOutputBytes)
		}
		if ev.ToolSuccess != nil && !*ev.ToolSuccess {
			tc.status = "error"
		} else {
			tc.status = "success"
		}
		if !tc.userToggled {
			tc.expanded = false
		}
		if !hasRunningAgentToolLocked(msg) {
			msg.activePhase = ""
		}
		as.chatScrollSeq++
	case protocol.AgentEventStatus:
		txt := strings.TrimSpace(ev.Status)
		if txt == "" {
			txt = strings.TrimSpace(ev.Text)
		}
		if txt != "" {
			txt = uibridge.LocalizeAgentStatus(txt, tr)
		}
		msg.statusText = txt
		as.statusBanner = txt
	case protocol.AgentEventApprovalRequest:
		if ev.Approval != nil {
			upsertMessageApprovalLocked(msg, approvalStateFromProtocol(tid, trimmedRunID, ev.Approval))
			as.chatScrollSeq++
		}
	case protocol.AgentEventApprovalResolved:
		if ev.Approval != nil && resolveMessageApprovalLocked(msg, ev.Approval.ID, ev.Approval.Decision, ev.Approval.OptionID) {
			as.chatScrollSeq++
		}
	case protocol.AgentEventQuestionRequest:
		if ev.Question != nil {
			upsertMessageQuestionLocked(msg, questionStateFromProtocol(tid, trimmedRunID, ev.Question))
			as.chatScrollSeq++
		}
	case protocol.AgentEventQuestionResolved:
		if ev.Question != nil && resolveMessageQuestionLocked(msg, tid, trimmedRunID, ev.Question) {
			as.chatScrollSeq++
		}
	case protocol.AgentEventTurnDone:
		msg.streaming = false
		msg.activePhase = ""
		if !msg.toolsUserToggled {
			msg.toolsExpanded = false
		}
		if !msg.thinkingUserToggled {
			msg.thinkingExpanded = false
		}
		for _, tc := range msg.tools {
			if !tc.userToggled {
				tc.expanded = false
			}
		}
		if strings.TrimSpace(ev.CheckpointID) != "" {
			msg.checkpointID = strings.TrimSpace(ev.CheckpointID)
		}
		if ev.ChangedFiles > 0 {
			msg.changedFiles = ev.ChangedFiles
		}
		if ev.Additions > 0 {
			msg.additions = ev.Additions
		}
		if ev.Deletions > 0 {
			msg.deletions = ev.Deletions
		}
		if len(ev.Artifacts) > 0 {
			for _, art := range ev.Artifacts {
				artState := uibridge.AgentArtifactState{
					ID:           art.ID,
					Name:         art.Name,
					MimeType:     art.MimeType,
					Size:         art.Size,
					Sha256:       art.Sha256,
					IsImage:      art.IsImage,
					RelPath:      art.RelPath,
					Kind:         art.Kind,
					Width:        art.Width,
					Height:       art.Height,
					AttachmentID: art.AttachmentID,
				}
				msg.artifacts = append(msg.artifacts, artState)
				if _, exists := ck.artifactsByID[art.ID]; !exists && strings.TrimSpace(art.ID) != "" {
					ck.artifactsByID[art.ID] = &agentArtifactDownload{state: artState}
				}
			}
		}
		if ev.EscalateHint != nil {
			msg.escalateHint = &uibridge.AgentEscalateHintState{
				Target: ev.EscalateHint.Target,
				Cwd:    ev.EscalateHint.Cwd,
				Reason: ev.EscalateHint.Reason,
			}
		}
		cancelled := strings.EqualFold(strings.TrimSpace(ev.Status), "cancelled")
		msg.cancelled = cancelled
		if cancelled {
			msg.statusText = tr("Cancelled")
		} else if st := strings.TrimSpace(ev.Status); st != "" && !isGenericAgentTurnDoneStatus(st) {
			msg.statusText = tr(st)
		} else {
			msg.statusText = ""
		}
		if cid := strings.TrimSpace(ev.ConversationID); cid != "" {
			as.conversationID = cid
			as.clearConversationUnreadDoneLocked(cid)
			persistLastSession = true
			if bg := as.findBackgroundRunLocked(trimmedRunID, tid); bg != nil {
				bg.conversationID = cid
			}
			requestHistory = true
		}
		if strings.TrimSpace(ev.Model) != "" {
			msg.model = strings.TrimSpace(ev.Model)
		}
		if ev.DurationMs > 0 {
			msg.durationMs = ev.DurationMs
		}
		if ev.InputTokens > 0 {
			msg.inputTokens = ev.InputTokens
		}
		if ev.OutputTokens > 0 {
			msg.outputTokens = ev.OutputTokens
		}
		if strings.TrimSpace(ev.Error) != "" {
			msg.errorText = strings.TrimSpace(ev.Error)
		}
		finalStatus := "success"
		if cancelled || ev.ExitCode != 0 || msg.errorText != "" {
			finalStatus = "error"
		}
		settleRunningToolsLocked(msg, finalStatus)
		as.markBackgroundRunFinishedLocked(trimmedRunID)
		if as.activeRunID == trimmedRunID || trimmedRunID == "" {
			as.activeRunID = ""
			as.stopElapsedTickerLocked()
		}
		as.statusBanner = ""
		as.chatScrollSeq++
		if nextQueued := cs.popNextQueuedOrSteerPromptLocked(cancelled); nextQueued != nil {
			go cs.sendAgentPromptWith(nextQueued.text, nextQueued.attachments, false)
		}
	case protocol.AgentEventError:
		errText := strings.TrimSpace(ev.Error)
		if errText == "" {
			errText = strings.TrimSpace(ev.Text)
		}
		if errText == "" {
			errText = tr("Agent execution failed.")
		}
		msg.errorText = errText
		msg.streaming = false
		msg.activePhase = ""
		settleRunningToolsLocked(msg, "error")
		if trimmedRunID != "" {
			as.markBackgroundRunFinishedLocked(trimmedRunID)
			as.discardRunLocked(trimmedRunID)
		}
		if as.activeRunID == trimmedRunID || trimmedRunID == "" {
			as.activeRunID = ""
			as.stopElapsedTickerLocked()
		}
		as.statusBanner = ""
		as.chatScrollSeq++
		if nextQueued := cs.popNextQueuedOrSteerPromptLocked(false); nextQueued != nil {
			go cs.sendAgentPromptWith(nextQueued.text, nextQueued.attachments, false)
		}
	}
	if !throttle {
		as.cancelPendingUIRefreshLocked()
	}
	as.mu.Unlock()

	if persistLastSession {
		cs.persistAgentLastSession()
	}
	if requestHistory {
		cs.requestAgentHistoryForCurrent()
	}
	if throttle {
		cs.scheduleAgentUIRefresh()
	} else {
		cs.updateSessionUI(func() {})
	}
}

func (as *sessionAgentState) discardRunLocked(runID string) {
	id := strings.TrimSpace(runID)
	if id == "" {
		return
	}
	if as.discardedRuns == nil {
		as.discardedRuns = make(map[string]struct{})
	}
	if _, exists := as.discardedRuns[id]; exists {
		return
	}
	as.discardedRuns[id] = struct{}{}
	as.discardedOrder = append(as.discardedOrder, id)
	if len(as.discardedOrder) > maxDiscardedAgentRuns {
		evict := as.discardedOrder[0]
		as.discardedOrder = as.discardedOrder[1:]
		delete(as.discardedRuns, evict)
	}
}

func (as *sessionAgentState) isRunDiscardedLocked(runID string) bool {
	if runID == "" || as.discardedRuns == nil {
		return false
	}
	_, ok := as.discardedRuns[runID]
	return ok
}

func (as *sessionAgentState) discardActiveRunLocked() string {
	runID := strings.TrimSpace(as.activeRunID)
	if runID == "" {
		return ""
	}
	as.markBackgroundRunFinishedLocked(runID)
	as.discardRunLocked(runID)
	if m := as.findMessageByRunLocked(runID); m != nil {
		m.streaming = false
		m.activePhase = ""
		m.cancelled = true
		settleRunningToolsLocked(m, "error")
	}
	as.activeRunID = ""
	as.statusBanner = ""
	as.stopElapsedTickerLocked()
	return runID
}

func (as *sessionAgentState) discardVisibleRunsLocked() {
	for _, m := range as.messages {
		if m != nil && strings.TrimSpace(m.runID) != "" {
			as.discardRunLocked(m.runID)
		}
	}
}

func settleRunningToolsLocked(m *agentChatMessage, status string) {
	if m == nil {
		return
	}
	for _, tc := range m.tools {
		if tc.status == "running" {
			tc.status = status
		}
	}
}

func (as *sessionAgentState) findMessageByRunLocked(runID string) *agentChatMessage {
	for i := len(as.messages) - 1; i >= 0; i-- {
		if as.messages[i].role == "assistant" && (runID == "" || as.messages[i].runID == runID) {
			return as.messages[i]
		}
	}
	return nil
}

func (as *sessionAgentState) ensureAssistantMessageLocked(runID string) *agentChatMessage {
	if m := as.findMessageByRunLocked(runID); m != nil {
		return m
	}
	as.msgSeq++
	agentID, agentName := as.currentAgentIdentityLocked()
	m := &agentChatMessage{
		id:            fmt.Sprintf("a-%d", as.msgSeq),
		runID:         runID,
		role:          "assistant",
		agentID:       agentID,
		agentName:     agentName,
		toolsExpanded: true,
		streaming:     true,
		activePhase:   "starting",
		startedAt:     time.Now(),
	}
	as.messages = append(as.messages, m)
	return m
}

func hasRunningAgentToolLocked(m *agentChatMessage) bool {
	if m == nil {
		return false
	}
	for _, tc := range m.tools {
		if tc.status == "running" {
			return true
		}
	}
	return false
}

func clearTransientAgentStatusLocked(m *agentChatMessage) {
	if m == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(m.statusText)) {
	case "running", "running…", "thinking…", "planning…",
		"preparing workspace checkpoint…", "starting…", "waiting for model response…",
		strings.ToLower(tr("Running…")), strings.ToLower(tr("Thinking…")), strings.ToLower(tr("Planning…")),
		strings.ToLower(tr("Preparing workspace checkpoint…")),
		strings.ToLower(tr("Starting…")),
		strings.ToLower(tr("Waiting for model response…")):
		m.statusText = ""
	default:
		lower := strings.ToLower(strings.TrimSpace(m.statusText))
		if strings.HasPrefix(lower, "starting ") || strings.HasPrefix(lower, "正在启动 ") {
			m.statusText = ""
		}
	}
}

func (as *sessionAgentState) currentAgentIdentityLocked() (id, name string) {
	id = strings.TrimSpace(as.selectedAgentID)
	if desc := findAgentDescriptor(as.agents, id); desc != nil && strings.TrimSpace(desc.Name) != "" {
		return desc.ID, strings.TrimSpace(desc.Name)
	}
	return id, id
}

func appendAssistantThinkingLocked(msg *agentChatMessage, delta string) {
	if msg == nil || delta == "" {
		return
	}
	if n := len(msg.blocks); n > 0 && msg.blocks[n-1].kind == "thinking" {
		msg.thinking += delta
		msg.blocks[n-1].text += delta
		return
	}
	if msg.thinking != "" && !strings.HasSuffix(msg.thinking, "\n") && !strings.HasPrefix(delta, "\n") {
		msg.thinking += "\n\n"
	}
	msg.thinking += delta
	msg.blocks = append(msg.blocks, agentMessageBlock{kind: "thinking", text: delta})
}

func appendAssistantTextLocked(msg *agentChatMessage, delta string) {
	if msg == nil || delta == "" {
		return
	}
	if msg.needTextBreak && msg.text != "" && !strings.HasSuffix(msg.text, "\n") && !strings.HasPrefix(delta, "\n") {
		msg.text += "\n\n"
	}
	msg.needTextBreak = false
	msg.text += delta
	if n := len(msg.blocks); n > 0 && msg.blocks[n-1].kind == "text" {
		msg.blocks[n-1].text += delta
		return
	}
	msg.blocks = append(msg.blocks, agentMessageBlock{kind: "text", text: delta})
}

func findOrAddToolLocked(msg *agentChatMessage, toolID, toolName string) *agentChatTool {
	id := strings.TrimSpace(toolID)
	name := strings.TrimSpace(toolName)
	if msg.text != "" {
		msg.needTextBreak = true
	}
	if id != "" {
		for _, tc := range msg.tools {
			if tc.id == id {
				if name != "" {
					tc.name = name
				}
				return tc
			}
		}
	} else if len(msg.tools) > 0 {
		last := msg.tools[len(msg.tools)-1]
		if last.status == "running" && (name == "" || last.name == name) {
			return last
		}
	}
	if id == "" {
		id = fmt.Sprintf("tool-%d", len(msg.tools)+1)
	}
	if name == "" {
		name = "tool"
	}
	tc := &agentChatTool{id: id, name: name, status: "running"}
	msg.tools = append(msg.tools, tc)
	msg.blocks = append(msg.blocks, agentMessageBlock{kind: "tool", toolID: tc.id})
	return tc
}

func agentDescriptorSelectable(desc protocol.AgentDescriptor) bool {
	return desc.Available && !desc.Disabled
}

func findSelectableAgentDescriptor(list []protocol.AgentDescriptor, id string) *protocol.AgentDescriptor {
	desc := findAgentDescriptor(list, id)
	if desc != nil && agentDescriptorSelectable(*desc) {
		return desc
	}
	return nil
}

func findAgentDescriptor(list []protocol.AgentDescriptor, id string) *protocol.AgentDescriptor {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil
	}
	for i := range list {
		if list[i].ID == target {
			return &list[i]
		}
	}
	return nil
}

func resolveAgentMode(desc protocol.AgentDescriptor, current string) string {
	trimmed := strings.TrimSpace(current)
	if trimmed != "" {
		for _, m := range desc.Modes {
			if m == trimmed {
				return trimmed
			}
		}
		if len(desc.Modes) > 0 {
			return uibridge.ResolveAgentModeWireValue(trimmed, desc.Modes)
		}
		return trimmed
	}
	if strings.TrimSpace(desc.DefaultMode) != "" {
		return strings.TrimSpace(desc.DefaultMode)
	}
	if len(desc.Modes) > 0 {
		return desc.Modes[0]
	}
	return uibridge.AgentModeAsk
}

func appendBoundedText(base, delta string, limit int) string {
	combined := base + delta
	if len(combined) <= limit {
		return combined
	}
	start := len(combined) - limit
	for start < len(combined) && !utf8.RuneStart(combined[start]) {
		start++
	}
	return combined[start:]
}

func (cs *controllerSession) selectAgent(agentID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	var reopenPTY bool
	var switchToPTY bool
	var closePTY bool
	as.mu.Lock()
	desc := findAgentDescriptor(as.agents, agentID)
	if desc == nil || !agentDescriptorSelectable(*desc) {
		as.mu.Unlock()
		return
	}
	changed := as.selectedAgentID != desc.ID
	if changed {
		as.detachActiveRunForNavigationLocked()
		as.settleExternalLiveHistoryLocked()
		as.discardVisibleRunsLocked()
		as.messages = nil
		as.statusBanner = ""
		as.stopElapsedTickerLocked()
	}
	as.selectedAgentID = desc.ID
	as.selectedMode = resolveAgentMode(*desc, "")
	if changed {
		as.clearQueueAndSteerLocked()
		as.externalInProgress = false
		as.activeWorktreePath = ""
		as.activeWorktreeBranch = ""
		as.conversationID = ""
		as.historyLoadReqID = ""
		as.historyLoading = false
		as.historyHasMore = false
		as.historyOrigin = ""
		as.historyQuery = ""
		as.modelPickerOpen = false
		as.modelQuery = ""
		as.effortPickerOpen = false
		as.errText = ""
		as.chatForceScrollBottom = true
		as.chatScrollTracker.AutoFollow = true
		as.chatScrollTracker.HasNewOutput = false
		as.resetCrewNavigationLocked(as.ensureCrewLocked().suppressAutoCrew)
	}
	if !desc.SupportsStream && desc.SupportsPty {
		if as.viewMode != 1 {
			as.viewMode = 1
			switchToPTY = true
		} else if changed {
			reopenPTY = true
		}
	} else if !desc.SupportsPty && desc.SupportsStream {
		if as.viewMode == 1 {
			as.viewMode = 0
			closePTY = true
		}
	} else if changed && as.viewMode == 1 {
		reopenPTY = true
	} else if changed && as.ptyOpenSent.Load() {
		closePTY = true
	}
	as.mu.Unlock()

	if changed {
		cs.persistAgentLastSession()
		cs.requestAgentHistoryForCurrent()
	}
	if closePTY {
		cs.closeAgentPTY()
	} else if switchToPTY || reopenPTY {
		cs.restartAgentPTY()
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentMode(mode string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.selectedMode = strings.TrimSpace(mode)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (as *sessionAgentState) currentSelectedModelLocked() string {
	if as == nil || as.selectedModelByAgent == nil {
		return ""
	}
	return strings.TrimSpace(as.selectedModelByAgent[as.selectedAgentID])
}

func (as *sessionAgentState) currentSelectedEffortLocked() string {
	if as == nil || as.selectedEffortByAgent == nil {
		return ""
	}
	return strings.TrimSpace(as.selectedEffortByAgent[as.selectedAgentID])
}

func clampAgentEffortForDescriptor(desc *protocol.AgentDescriptor, model, effort string) string {
	norm := strings.ToLower(strings.TrimSpace(effort))
	if norm == "" || desc == nil {
		return norm
	}
	supported := desc.ReasoningEfforts
	targetModel := strings.TrimSpace(model)
	if targetModel == "" {
		targetModel = strings.TrimSpace(desc.DefaultModel)
	}
	if targetModel != "" {
		for _, m := range desc.Models {
			if strings.EqualFold(strings.TrimSpace(m.ID), targetModel) {
				if len(m.SupportedEfforts) > 0 {
					supported = m.SupportedEfforts
				}
				break
			}
		}
	}
	if len(supported) == 0 && len(desc.Models) == 0 && len(desc.ReasoningEfforts) == 0 {
		opt := uibridge.AgentOption{
			ID:           desc.ID,
			Kind:         desc.Kind,
			DefaultModel: desc.DefaultModel,
		}
		supported, _ = uibridge.EffectiveAgentModelEfforts(opt, model)
	}
	if len(supported) == 0 {
		return ""
	}
	for _, s := range supported {
		if strings.EqualFold(strings.TrimSpace(s), norm) {
			return strings.ToLower(strings.TrimSpace(s))
		}
	}
	return ""
}

func (cs *controllerSession) selectAgentModel(model string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	trimmed := strings.TrimSpace(model)
	as.mu.Lock()
	if as.selectedAgentID != "" {
		if as.selectedModelByAgent == nil {
			as.selectedModelByAgent = make(map[string]string)
		}
		if as.selectedEffortByAgent == nil {
			as.selectedEffortByAgent = make(map[string]string)
		}
		as.selectedModelByAgent[as.selectedAgentID] = trimmed
		desc := findAgentDescriptor(as.agents, as.selectedAgentID)
		as.selectedEffortByAgent[as.selectedAgentID] = clampAgentEffortForDescriptor(
			desc,
			trimmed,
			as.selectedEffortByAgent[as.selectedAgentID],
		)
	}
	as.modelPickerOpen = false
	as.modelQuery = ""
	if as.viewMode == 0 {
		as.composerFocusPending = true
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentEffort(effort string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	norm := strings.ToLower(strings.TrimSpace(effort))
	as.mu.Lock()
	if as.selectedAgentID != "" {
		if as.selectedEffortByAgent == nil {
			as.selectedEffortByAgent = make(map[string]string)
		}
		desc := findAgentDescriptor(as.agents, as.selectedAgentID)
		if norm != "" && desc != nil {
			norm = clampAgentEffortForDescriptor(desc, as.currentSelectedModelLocked(), norm)
		}
		as.selectedEffortByAgent[as.selectedAgentID] = norm
	}
	as.effortPickerOpen = false
	if as.viewMode == 0 {
		as.composerFocusPending = true
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentModelPicker() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.modelPickerOpen = !as.modelPickerOpen
	if as.modelPickerOpen {
		as.effortPickerOpen = false
		as.dirPickerOpen = false
		as.historyOpen = false
		as.ensureCrewLocked().poolOpen = false
		ck := as.ensureCockpitLocked()
		ck.slashMenuOpen = false
		ck.atMenuOpen = false
	} else {
		as.modelQuery = ""
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentModelQuery(q string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.modelQuery = q
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentEffortPicker() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.effortPickerOpen = !as.effortPickerOpen
	if as.effortPickerOpen {
		as.modelPickerOpen = false
		as.modelQuery = ""
		as.dirPickerOpen = false
		as.historyOpen = false
		as.ensureCrewLocked().poolOpen = false
		ck := as.ensureCockpitLocked()
		ck.slashMenuOpen = false
		ck.atMenuOpen = false
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentDraft(val string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.draft = val
	as.mu.Unlock()
	cs.updateAgentComposerMenus(val)
}

func (as *sessionAgentState) hasStreamingHistoryLocked() bool {
	if as == nil {
		return false
	}
	if as.externalInProgress {
		return true
	}
	for _, m := range as.messages {
		if m != nil && m.runID == "" && m.streaming {
			return true
		}
	}
	return false
}

func (as *sessionAgentState) settleExternalLiveHistoryLocked() {
	if as == nil {
		return
	}
	as.externalInProgress = false
	if len(as.messages) == 0 {
		return
	}
	next := as.messages[:0]
	for _, m := range as.messages {
		if m == nil {
			continue
		}
		if m.id == "hist-live" &&
			strings.TrimSpace(m.text) == "" &&
			strings.TrimSpace(m.thinking) == "" &&
			len(m.tools) == 0 &&
			m.approval == nil &&
			len(m.approvals) == 0 &&
			len(m.questions) == 0 &&
			len(m.artifacts) == 0 {
			continue
		}
		if m.runID == "" {
			if m.streaming {
				m.streaming = false
				m.activePhase = ""
				if !m.toolsUserToggled {
					m.toolsExpanded = false
				}
				if !m.thinkingUserToggled {
					m.thinkingExpanded = false
				}
			}
			settleRunningToolsLocked(m, "success")
			for _, tc := range m.tools {
				if tc != nil && !tc.userToggled {
					tc.expanded = false
				}
			}
		}
		next = append(next, m)
	}
	as.messages = next
}

func parseHistMessageSeq(id string) (int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(id), "hist-")
	if !ok || rest == "" {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func (cs *controllerSession) submitAgentDraft(text string) bool {
	trimmed := strings.TrimSpace(text)
	if uibridge.IsDeskPeerSlashShortcut(trimmed) {
		cs.selectAgentSlashCommand(trimmed)
		return true
	}
	cs.setAgentDraft(text)
	return cs.sendAgentPromptResult()
}

func (cs *controllerSession) sendAgentPrompt() {
	_ = cs.sendAgentPromptResult()
}

func (cs *controllerSession) sendAgentPromptNow() {
	_ = cs.sendAgentPromptNowResult()
}

func (cs *controllerSession) sendAgentPromptResult() bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	as.mu.Lock()
	prompt := strings.TrimSpace(as.draft)
	queueForExternal := as.externalInProgress && as.activeRunID == ""
	as.mu.Unlock()
	if queueForExternal {
		return cs.enqueueAgentPromptResult(prompt)
	}
	return cs.sendAgentPromptWith(prompt, nil, true)
}

func (cs *controllerSession) sendAgentPromptNowResult() bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	as.mu.Lock()
	prompt := strings.TrimSpace(as.draft)
	as.mu.Unlock()
	return cs.sendAgentPromptWith(prompt, nil, true)
}

func (cs *controllerSession) sendAgentPromptWith(
	rawPrompt string,
	overrideAttachments []uibridge.AgentAttachmentState,
	usePendingComposer bool,
) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	prompt := strings.TrimSpace(rawPrompt)
	as.mu.Lock()
	desc := findAgentDescriptor(as.agents, as.selectedAgentID)
	var readyIDs []string
	var readyStates []uibridge.AgentAttachmentState
	if usePendingComposer {
		for _, att := range as.pendingAttachments {
			if att.uploading {
				as.errText = tr("Wait for attachments to finish uploading before sending.")
				as.mu.Unlock()
				cs.updateSessionUI(func() {})
				return false
			}
			if strings.TrimSpace(att.errText) != "" || !att.ready {
				as.errText = tr("Retry or remove failed attachments before sending.")
				as.mu.Unlock()
				cs.updateSessionUI(func() {})
				return false
			}
			readyIDs = append(readyIDs, att.id)
			readyStates = append(readyStates, att.toBridge())
		}
	} else {
		for _, att := range overrideAttachments {
			if strings.TrimSpace(att.ID) != "" {
				readyIDs = append(readyIDs, att.ID)
				readyStates = append(readyStates, att)
			}
		}
	}
	crewObjective, isCrewCmd := uibridge.ParseCrewSlashCommand(prompt)
	if isCrewCmd || as.ensureCrewLocked().modeEnabled {
		return cs.startAgentCrewFromPromptLocked(as, desc, prompt, crewObjective, isCrewCmd, readyIDs, readyStates, usePendingComposer)
	}
	if (prompt == "" && len(readyIDs) == 0) || as.activeRunID != "" || as.selectedAgentID == "" || as.currentCwd == "" || (desc != nil && !agentDescriptorSelectable(*desc)) {
		as.mu.Unlock()
		return false
	}
	runID := protocol.NewID()
	agentID, agentName := as.currentAgentIdentityLocked()
	cwd := as.currentCwd
	convID := as.conversationID
	mode := as.selectedMode
	model := as.currentSelectedModelLocked()
	effort := as.currentSelectedEffortLocked()
	policy := as.ensureCockpitLocked().approvalPolicy
	useWT := as.ensureCockpitLocked().ensureUpgradeLocked().useWorktree
	sendFn := as.sendFn
	as.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:            protocol.AgentMsgRun,
		RunID:           runID,
		TaskID:          runID,
		AgentID:         agentID,
		Cwd:             cwd,
		Prompt:          prompt,
		ConversationID:  convID,
		Mode:            mode,
		Model:           model,
		ReasoningEffort: effort,
		ApprovalPolicy:  policy,
		AttachmentIDs:   readyIDs,
		UseWorktree:     useWT,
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
	if as.activeRunID != "" {
		as.mu.Unlock()
		return false
	}
	as.settleExternalLiveHistoryLocked()
	if usePendingComposer {
		as.draft = ""
		as.pendingAttachments = nil
	}
	ck := as.ensureCockpitLocked()
	ck.slashMenuOpen = false
	ck.atMenuOpen = false
	as.modelPickerOpen = false
	as.modelQuery = ""
	as.effortPickerOpen = false
	ck.activeTaskID = runID
	as.activeWorktreePath = ""
	as.activeWorktreeBranch = ""
	as.errText = ""
	as.statusBanner = ""
	as.historyLoadReqID = ""
	as.historyLoading = false
	startedAt := time.Now()
	as.activeRunID = runID
	as.rememberRunMetadataLocked(runID, runID, agentID, agentName, cwd, convID, prompt, readyStates, startedAt)
	if convID != "" {
		as.upsertRecentSessionFromActivityLocked(agentID, cwd, convID, prompt, startedAt.Unix())
	}
	as.msgSeq++
	as.messages = append(as.messages, &agentChatMessage{
		id:          fmt.Sprintf("u-%d", as.msgSeq),
		runID:       runID,
		role:        "user",
		text:        prompt,
		attachments: readyStates,
	})
	as.msgSeq++
	as.messages = append(as.messages, &agentChatMessage{
		id:            fmt.Sprintf("a-%d", as.msgSeq),
		runID:         runID,
		role:          "assistant",
		agentID:       agentID,
		agentName:     agentName,
		toolsExpanded: true,
		streaming:     true,
		activePhase:   "starting",
		statusText:    tr("Preparing workspace checkpoint…"),
		startedAt:     startedAt,
	})
	as.chatScrollSeq++
	as.chatForceScrollBottom = true
	as.chatScrollTracker.AutoFollow = true
	as.chatScrollTracker.HasNewOutput = false
	cs.startAgentElapsedTickerLocked(as)
	as.mu.Unlock()

	var sendErr error
	if sendFn != nil {
		sendErr = sendFn(msg)
	} else {
		sendErr = cs.channels.Agent.SendText(string(wire))
	}
	if sendErr != nil {
		as.mu.Lock()
		as.markBackgroundRunFinishedLocked(runID)
		as.discardRunLocked(runID)
		if as.activeRunID == runID {
			as.activeRunID = ""
		}
		if m := as.findMessageByRunLocked(runID); m != nil {
			m.streaming = false
			m.errorText = sendErr.Error()
			settleRunningToolsLocked(m, "error")
		} else {
			as.errText = sendErr.Error()
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	cs.updateSessionUI(func() {})
	return true
}

func (cs *controllerSession) cancelAgentRun() {
	cs.cancelAgentRunInternal(false)
}

func (cs *controllerSession) cancelAgentRunInternal(fromSteer bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	if !fromSteer && as.cockpit != nil && as.cockpit.upgrade != nil {
		as.cockpit.upgrade.steerPending = nil
	}
	runID := as.activeRunID
	if runID == "" {
		as.mu.Unlock()
		return
	}
	as.markBackgroundRunFinishedLocked(runID)
	as.statusBanner = tr("Cancelling current run…")
	as.mu.Unlock()

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:  protocol.AgentMsgCancel,
		RunID: runID,
	}); err != nil {
		as.mu.Lock()
		as.discardRunLocked(runID)
		if as.activeRunID == runID {
			as.activeRunID = ""
		}
		if m := as.findMessageByRunLocked(runID); m != nil {
			m.streaming = false
			m.errorText = err.Error()
			settleRunningToolsLocked(m, "error")
		}
		as.statusBanner = ""
		as.errText = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentToolCard(msgID, toolID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m.id == msgID {
			for _, tc := range m.tools {
				if tc.id == toolID {
					tc.userToggled = true
					tc.expanded = !tc.expanded
					break
				}
			}
			break
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentThinking(msgID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m.id == msgID {
			m.thinkingUserToggled = true
			m.thinkingExpanded = !m.thinkingExpanded
			break
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleAgentHistoryMessages(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	convID := strings.TrimSpace(msg.ConversationID)
	isRefresh := msg.Refresh

	as.mu.Lock()
	if isRefresh {
		// Server-pushed or manual live refresh snapshots must strictly match the
		// currently active conversation and never clobber an active DeskPeer run
		// or an in-flight authoritative history_load request.
		if convID == "" || as.conversationID == "" || convID != as.conversationID || as.activeRunID != "" {
			as.mu.Unlock()
			return
		}
		if reqID == "" && as.historyLoadReqID != "" {
			as.mu.Unlock()
			return
		}
		if reqID != "" && as.historyLoadReqID != "" && reqID != as.historyLoadReqID {
			as.mu.Unlock()
			return
		}
	} else {
		if reqID != "" && as.historyLoadReqID != "" && reqID != as.historyLoadReqID {
			as.mu.Unlock()
			return
		}
		if convID != "" && as.conversationID != "" && convID != as.conversationID {
			as.mu.Unlock()
			return
		}
		if convID != "" && as.conversationID == "" {
			as.mu.Unlock()
			return
		}
	}
	matchedLoadReq := reqID != "" && as.historyLoadReqID != "" && reqID == as.historyLoadReqID
	if matchedLoadReq || (!isRefresh && reqID == "" && as.historyLoadReqID != "") {
		as.historyLoadReqID = ""
		as.historyLoading = false
	}
	reattachingActiveRun := !isRefresh &&
		as.activeRunID != "" &&
		convID != "" &&
		as.conversationID != "" &&
		convID == as.conversationID &&
		(matchedLoadReq || reqID == "")
	// Do not overwrite messages on an unsolicited non-refresh load if the user has
	// already started sending or messages were already populated.
	if !reattachingActiveRun && ((!isRefresh && !matchedLoadReq && len(as.messages) > 0) || as.activeRunID != "") {
		as.mu.Unlock()
		return
	}
	if matchedLoadReq || !isRefresh {
		as.statusBanner = ""
	}
	var activeRunTail []*agentChatMessage
	histInput := msg.Messages
	effInProgress := msg.InProgress
	if reattachingActiveRun {
		effInProgress = false
		var aActive *agentChatMessage
		for _, existing := range as.messages {
			if existing != nil && existing.runID == as.activeRunID {
				activeRunTail = append(activeRunTail, existing)
				if existing.role == "assistant" {
					aActive = existing
				}
			}
		}
		taskID := ""
		if as.cockpit != nil {
			taskID = as.cockpit.activeTaskID
		}
		activePrompt, _, _ := as.resolveRunPromptAndAttachmentsLocked(as.activeRunID, taskID, nil)
		histInput = trimHistoryMessagesForActiveRunLocked(msg.Messages, msg.InProgress, activePrompt, aActive)
	}

	// Never wipe non-empty messages on an empty live refresh slice (Seam B.3).
	if isRefresh && len(msg.Messages) == 0 && len(as.messages) > 0 {
		var nextQueued *agentQueuedPrompt
		if msg.InProgress {
			as.externalInProgress = true
			cs.startAgentElapsedTickerLocked(as)
		} else {
			as.settleExternalLiveHistoryLocked()
			if as.activeRunID == "" && !as.hasStreamingHistoryLocked() {
				as.stopElapsedTickerLocked()
			}
			nextQueued = cs.popNextQueuedOrSteerPromptLocked(false)
		}
		as.mu.Unlock()
		if nextQueued != nil {
			go cs.sendAgentPromptWith(nextQueued.text, nextQueued.attachments, false)
		}
		cs.updateSessionUI(func() {})
		return
	}

	// Preserve user disclosure state and live timer across live refreshes so
	// expanding/collapsing Thinking or Actions does not flicker on 1.5s updates (L-028, L-242).
	type prevExpandState struct {
		thinking        bool
		thinkingToggled bool
		tools           bool
		toolsToggled    bool
		startedAt       time.Time
		toolExp         map[string]bool
		toolToggled     map[string]bool
		toolFull        map[string]bool
		blockExp        map[string]bool
	}
	prevByMsgID := make(map[string]prevExpandState, len(as.messages))
	for _, old := range as.messages {
		if old == nil {
			continue
		}
		te := make(map[string]bool, len(old.tools))
		tt := make(map[string]bool, len(old.tools))
		tf := make(map[string]bool, len(old.tools))
		for _, ot := range old.tools {
			if ot == nil {
				continue
			}
			if ot.expanded {
				te[ot.id] = true
			}
			if ot.userToggled {
				tt[ot.id] = true
			}
			if ot.fullOutput {
				tf[ot.id] = true
			}
		}
		var be map[string]bool
		if len(old.blockExpanded) > 0 {
			be = cloneStringMap(old.blockExpanded)
		}
		prevByMsgID[old.id] = prevExpandState{
			thinking:        old.thinkingExpanded,
			thinkingToggled: old.thinkingUserToggled,
			tools:           old.toolsExpanded,
			toolsToggled:    old.toolsUserToggled,
			startedAt:       old.startedAt,
			toolExp:         te,
			toolToggled:     tt,
			toolFull:        tf,
			blockExp:        be,
		}
	}

	agentID, agentName := as.currentAgentIdentityLocked()
	if aid := strings.TrimSpace(msg.AgentID); aid != "" {
		agentID = aid
		if desc := findAgentDescriptor(as.agents, aid); desc != nil && strings.TrimSpace(desc.Name) != "" {
			agentName = strings.TrimSpace(desc.Name)
		} else if agentName == "" {
			agentName = aid
		}
	}

	lastAssistantIdx := -1
	for i := len(histInput) - 1; i >= 0; i-- {
		if !strings.EqualFold(strings.TrimSpace(histInput[i].Role), "user") {
			lastAssistantIdx = i
			break
		}
	}

	msgBaseOffset := max(0, msg.TotalMessages-len(msg.Messages))
	restored := make([]*agentChatMessage, 0, len(as.messages)+len(histInput)+2)
	if isRefresh && msgBaseOffset > 0 && len(as.messages) > 0 {
		for _, old := range as.messages {
			if old == nil {
				continue
			}
			if seq, ok := parseHistMessageSeq(old.id); ok && seq <= msgBaseOffset {
				if old.streaming {
					old.streaming = false
					old.activePhase = ""
					if !old.toolsUserToggled {
						old.toolsExpanded = false
					}
					if !old.thinkingUserToggled {
						old.thinkingExpanded = false
					}
					settleRunningToolsLocked(old, "success")
				}
				restored = append(restored, old)
			}
		}
	}

	for i, hm := range histInput {
		role := strings.ToLower(strings.TrimSpace(hm.Role))
		if role != "user" {
			role = "assistant"
		}
		text := strings.TrimSpace(hm.Text)
		thinking := strings.TrimSpace(hm.Thinking)
		isStreaming := !reattachingActiveRun && role == "assistant" && (hm.InProgress || (effInProgress && i == lastAssistantIdx))
		if text == "" && thinking == "" && len(hm.Tools) == 0 && len(hm.Blocks) == 0 && !isStreaming {
			continue
		}
		absNum := msgBaseOffset + i + 1
		msgID := fmt.Sprintf("hist-%d", absNum)
		prevExp, hasPrev := prevByMsgID[msgID]
		if !hasPrev && role == "assistant" && i == lastAssistantIdx {
			if livePrev, ok := prevByMsgID["hist-live"]; ok {
				prevExp = livePrev
			}
		}
		startedAt := prevExp.startedAt
		if isStreaming && startedAt.IsZero() {
			if hm.Timestamp > 0 {
				startedAt = time.Unix(hm.Timestamp, 0)
			} else {
				startedAt = time.Now()
			}
		}
		toolsExpanded := isStreaming
		if prevExp.toolsToggled {
			toolsExpanded = prevExp.tools
		}
		m := &agentChatMessage{
			id:                  msgID,
			role:                role,
			agentID:             agentID,
			agentName:           agentName,
			text:                text,
			thinking:            thinking,
			thinkingExpanded:    prevExp.thinking,
			thinkingUserToggled: prevExp.thinkingToggled,
			toolsExpanded:       toolsExpanded,
			toolsUserToggled:    prevExp.toolsToggled,
			blockExpanded:       prevExp.blockExp,
			startedAt:           startedAt,
			model:               strings.TrimSpace(hm.Model),
			streaming:           isStreaming,
		}
		if role == "assistant" {
			toolBaseOffset := max(0, hm.TotalTools-len(hm.Tools))
			aliasToToolID := make(map[string]string, len(hm.Tools)*3)
			for idx, ht := range hm.Tools {
				status := strings.ToLower(strings.TrimSpace(ht.Status))
				switch status {
				case "error", "running":
				default:
					status = "success"
				}
				toolID := strings.TrimSpace(ht.ID)
				if toolID == "" {
					if hm.TotalTools > 0 {
						toolID = fmt.Sprintf("ht-%d-%d", absNum, toolBaseOffset+idx+1)
					} else {
						toolID = fmt.Sprintf("ht-%d", idx+1)
					}
				}
				tc := &agentChatTool{
					id:          toolID,
					name:        strings.TrimSpace(ht.Name),
					summary:     strings.TrimSpace(ht.Summary),
					output:      strings.TrimSpace(ht.Output),
					status:      status,
					expanded:    prevExp.toolExp[toolID],
					userToggled: prevExp.toolToggled[toolID],
					fullOutput:  prevExp.toolFull[toolID],
				}
				if tc.name == "" {
					tc.name = "tool"
				}
				m.tools = append(m.tools, tc)
				aliasToToolID[toolID] = toolID
				aliasToToolID[fmt.Sprintf("ht-%d", idx+1)] = toolID
				aliasToToolID[fmt.Sprintf("ht-%d", toolBaseOffset+idx+1)] = toolID
				aliasToToolID[fmt.Sprintf("ht-%d-%d", absNum, toolBaseOffset+idx+1)] = toolID
			}
			if len(hm.Blocks) > 0 {
				var textParts []string
				var thinkParts []string
				for _, hb := range hm.Blocks {
					switch strings.ToLower(strings.TrimSpace(hb.Kind)) {
					case "thinking":
						if strings.TrimSpace(hb.Text) == "" {
							continue
						}
						thinkParts = append(thinkParts, strings.TrimSpace(hb.Text))
						if n := len(m.blocks); n > 0 && m.blocks[n-1].kind == "thinking" {
							m.blocks[n-1].text += "\n\n" + hb.Text
						} else {
							m.blocks = append(m.blocks, agentMessageBlock{kind: "thinking", text: hb.Text})
						}
					case "tool":
						rawTID := strings.TrimSpace(hb.ToolID)
						resolved := aliasToToolID[rawTID]
						if resolved == "" {
							continue
						}
						m.blocks = append(m.blocks, agentMessageBlock{kind: "tool", toolID: resolved})
					case "text":
						if strings.TrimSpace(hb.Text) == "" {
							continue
						}
						textParts = append(textParts, strings.TrimSpace(hb.Text))
						if n := len(m.blocks); n > 0 && m.blocks[n-1].kind == "text" {
							m.blocks[n-1].text += "\n\n" + hb.Text
						} else {
							m.blocks = append(m.blocks, agentMessageBlock{kind: "text", text: hb.Text})
						}
					}
				}
				if m.thinking == "" && len(thinkParts) > 0 {
					m.thinking = strings.Join(thinkParts, "\n\n")
				}
				if m.text == "" && len(textParts) > 0 {
					m.text = strings.Join(textParts, "\n\n")
				}
			}
			if len(m.blocks) == 0 {
				if thinking != "" {
					m.blocks = append(m.blocks, agentMessageBlock{kind: "thinking", text: thinking})
				}
				for _, tc := range m.tools {
					m.blocks = append(m.blocks, agentMessageBlock{kind: "tool", toolID: tc.id})
				}
				if text != "" {
					m.blocks = append(m.blocks, agentMessageBlock{kind: "text", text: text})
				}
			}
		}
		restored = append(restored, m)
	}

	if effInProgress && (len(restored) == 0 || restored[len(restored)-1].role == "user") {
		livePrev := prevByMsgID["hist-live"]
		startedAt := livePrev.startedAt
		if startedAt.IsZero() {
			startedAt = time.Now()
		}
		liveToolsExp := true
		if livePrev.toolsToggled {
			liveToolsExp = livePrev.tools
		}
		restored = append(restored, &agentChatMessage{
			id:                  "hist-live",
			role:                "assistant",
			agentID:             agentID,
			agentName:           agentName,
			thinkingExpanded:    livePrev.thinking,
			thinkingUserToggled: livePrev.thinkingToggled,
			toolsExpanded:       liveToolsExp,
			toolsUserToggled:    livePrev.toolsToggled,
			startedAt:           startedAt,
			streaming:           true,
		})
	}
	if reattachingActiveRun {
		restored = as.mergeRestoredHistoryWithActiveRunLocked(restored, activeRunTail)
	}

	as.messages = restored
	as.historyHasMore = msg.HasMore
	as.externalInProgress = effInProgress && as.activeRunID == ""
	if as.activeRunID != "" || as.hasStreamingHistoryLocked() {
		cs.startAgentElapsedTickerLocked(as)
	} else {
		as.stopElapsedTickerLocked()
	}
	var nextQueued *agentQueuedPrompt
	if isRefresh && !msg.InProgress && as.activeRunID == "" {
		nextQueued = cs.popNextQueuedOrSteerPromptLocked(false)
	}
	if len(restored) > 0 {
		as.chatScrollSeq++
		if !isRefresh {
			as.chatForceScrollBottom = true
		}
	}
	as.mu.Unlock()
	if nextQueued != nil {
		go cs.sendAgentPromptWith(nextQueued.text, nextQueued.attachments, false)
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) copyAgentText(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(text)); err != nil {
		cs.showSessionToast(tr("Copy failed"), badgeDanger)
		return
	}
	cs.showSessionToast(tr("Copied"), badgeSuccess)
}

func isGenericAgentTurnDoneStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "completed", "complete", "success", "ok", "done", "error", "failed", "cancelled", "canceled":
		return true
	default:
		return false
	}
}
