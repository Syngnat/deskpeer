package main

import (
	"fmt"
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

func (cs *controllerSession) handleAgentStreamEventWithMeta(taskID, runID string, msgSeq int64, ev *protocol.AgentStreamEvent) {
	as := cs.ensureAgentState()
	if as == nil || ev == nil {
		return
	}
	as.ready.Store(true)
	throttle := false
	requestHistory := false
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
	if trimmedRunID != "" && as.isRunDiscardedLocked(trimmedRunID) {
		as.mu.Unlock()
		return
	}
	msg := as.ensureAssistantMessageLocked(trimmedRunID)
	ck := as.ensureCockpitLocked()
	seq := ev.Seq
	if seq == 0 {
		seq = msgSeq
	}
	tid := nonEmptyString(trimmedTaskID, nonEmptyString(ck.activeTaskID, trimmedRunID))
	if seq > 0 && tid != "" && seq > ck.taskSeqs[tid] {
		ck.taskSeqs[tid] = seq
	}
	switch ev.Kind {
	case protocol.AgentEventSessionInit:
		if strings.TrimSpace(ev.ConversationID) != "" {
			as.conversationID = strings.TrimSpace(ev.ConversationID)
		}
		if strings.TrimSpace(ev.Model) != "" {
			msg.model = strings.TrimSpace(ev.Model)
		}
		if st := strings.TrimSpace(ev.Status); st != "" {
			msg.statusText = tr(st)
		}
	case protocol.AgentEventThinkingDelta:
		msg.thinking += ev.Text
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
		if strings.TrimSpace(ev.ConversationID) != "" {
			as.conversationID = strings.TrimSpace(ev.ConversationID)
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
		if as.activeRunID == trimmedRunID || trimmedRunID == "" {
			as.activeRunID = ""
			as.stopElapsedTickerLocked()
		}
		as.statusBanner = ""
		as.chatScrollSeq++
		if nextQueued := cs.popNextQueuedOrSteerPromptLocked(cancelled); nextQueued != "" {
			go cs.sendAgentPromptWith(nextQueued, nil, false)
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
			as.discardRunLocked(trimmedRunID)
		}
		if as.activeRunID == trimmedRunID || trimmedRunID == "" {
			as.activeRunID = ""
			as.stopElapsedTickerLocked()
		}
		as.statusBanner = ""
		as.chatScrollSeq++
		if nextQueued := cs.popNextQueuedOrSteerPromptLocked(false); nextQueued != "" {
			go cs.sendAgentPromptWith(nextQueued, nil, false)
		}
	}
	as.mu.Unlock()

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
		strings.ToLower(tr("Running…")), strings.ToLower(tr("Thinking…")), strings.ToLower(tr("Planning…")):
		m.statusText = ""
	}
}

func (as *sessionAgentState) currentAgentIdentityLocked() (id, name string) {
	id = strings.TrimSpace(as.selectedAgentID)
	if desc := findAgentDescriptor(as.agents, id); desc != nil && strings.TrimSpace(desc.Name) != "" {
		return desc.ID, strings.TrimSpace(desc.Name)
	}
	return id, id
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
	var cancelRunID string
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
	as.selectedAgentID = desc.ID
	as.selectedMode = resolveAgentMode(*desc, "")
	if changed {
		cancelRunID = as.discardActiveRunLocked()
		as.clearQueueAndSteerLocked()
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

	if cancelRunID != "" {
		_ = cs.sendAgentMsg(protocol.AgentMessage{Type: protocol.AgentMsgCancel, RunID: cancelRunID})
	}
	if changed {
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

func (cs *controllerSession) sendAgentPromptResult() bool {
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
			if att.ready && att.errText == "" {
				readyIDs = append(readyIDs, att.id)
				readyStates = append(readyStates, att.toBridge())
			}
		}
	} else {
		for _, att := range overrideAttachments {
			if strings.TrimSpace(att.ID) != "" {
				readyIDs = append(readyIDs, att.ID)
				readyStates = append(readyStates, att)
			}
		}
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
	as.errText = ""
	as.statusBanner = ""
	as.historyLoadReqID = ""
	as.historyLoading = false
	as.activeRunID = runID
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
		startedAt:     time.Now(),
	})
	as.chatScrollSeq++
	as.chatForceScrollBottom = true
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
		as.cockpit.upgrade.steerPending = ""
	}
	runID := as.activeRunID
	if runID == "" {
		as.mu.Unlock()
		return
	}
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

	as.mu.Lock()
	if reqID != "" && as.historyLoadReqID != "" && reqID != as.historyLoadReqID {
		as.mu.Unlock()
		return
	}
	if convID != "" && as.conversationID != "" && convID != as.conversationID {
		as.mu.Unlock()
		return
	}
	if reqID == "" || reqID == as.historyLoadReqID {
		as.historyLoadReqID = ""
		as.historyLoading = false
	}
	// Do not overwrite messages if the user has already started sending in this conversation.
	if len(as.messages) > 0 || as.activeRunID != "" {
		as.mu.Unlock()
		return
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

	restored := make([]*agentChatMessage, 0, len(msg.Messages))
	for _, hm := range msg.Messages {
		role := strings.ToLower(strings.TrimSpace(hm.Role))
		if role != "user" {
			role = "assistant"
		}
		text := strings.TrimSpace(hm.Text)
		thinking := strings.TrimSpace(hm.Thinking)
		if text == "" && thinking == "" && len(hm.Tools) == 0 {
			continue
		}
		as.msgSeq++
		m := &agentChatMessage{
			id:        fmt.Sprintf("hist-%d", as.msgSeq),
			role:      role,
			agentID:   agentID,
			agentName: agentName,
			text:      text,
			thinking:  thinking,
			model:     strings.TrimSpace(hm.Model),
			streaming: false,
		}
		if role == "assistant" {
			for idx, ht := range hm.Tools {
				status := strings.ToLower(strings.TrimSpace(ht.Status))
				if status != "error" {
					status = "success"
				}
				tc := &agentChatTool{
					id:      fmt.Sprintf("ht-%d-%d", as.msgSeq, idx+1),
					name:    strings.TrimSpace(ht.Name),
					summary: strings.TrimSpace(ht.Summary),
					output:  strings.TrimSpace(ht.Output),
					status:  status,
				}
				if tc.name == "" {
					tc.name = "tool"
				}
				m.tools = append(m.tools, tc)
				m.blocks = append(m.blocks, agentMessageBlock{kind: "tool", toolID: tc.id})
			}
			if text != "" {
				m.blocks = append(m.blocks, agentMessageBlock{kind: "text", text: text})
			}
		}
		restored = append(restored, m)
	}

	as.messages = restored
	as.historyHasMore = msg.HasMore
	if len(restored) > 0 {
		as.chatScrollSeq++
		as.chatForceScrollBottom = true
	}
	as.mu.Unlock()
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
