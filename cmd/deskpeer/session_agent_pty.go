package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

func (cs *controllerSession) switchAgentViewMode(nextMode int) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	if nextMode != 1 {
		nextMode = 0
	}
	var needStartPTY bool
	as.mu.Lock()
	if as.viewMode == nextMode {
		as.mu.Unlock()
		return
	}
	desc := findAgentDescriptor(as.agents, as.selectedAgentID)
	if nextMode == 0 && desc != nil && !desc.SupportsStream {
		as.errText = tr("This AI Agent only supports Raw CLI Terminal mode.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	if nextMode == 1 && desc != nil && !desc.SupportsPty {
		as.errText = tr("This AI Agent only supports Chat Stream mode.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	// Preserve any running stream turn and live PTY across view toggles;
	// only start or restart PTY when none is running or context changed.
	as.viewMode = nextMode
	as.errText = ""
	if nextMode == 1 {
		sameContext := as.ptyAgentID == as.selectedAgentID &&
			as.ptyCwd == as.currentCwd &&
			as.ptyConversationID == as.conversationID
		if as.ptyOpenSent.Load() && !as.ptyExited && sameContext {
			as.ptyFocusPending = true
		} else {
			needStartPTY = true
		}
	} else {
		as.composerFocusPending = true
	}
	as.mu.Unlock()

	if needStartPTY {
		cs.restartAgentPTY()
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) openAgentPTY() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	agentID := as.selectedAgentID
	desc := findAgentDescriptor(as.agents, agentID)
	if desc != nil && !agentDescriptorSelectable(*desc) {
		as.mu.Unlock()
		return
	}
	cwd := as.currentCwd
	convID := as.conversationID
	mode := as.selectedMode
	model := as.currentSelectedModelLocked()
	effort := as.currentSelectedEffortLocked()
	sendFn := as.sendFn
	cols := as.ptyDesiredCols
	rows := as.ptyDesiredRows
	as.mu.Unlock()

	if agentID == "" || strings.TrimSpace(cwd) == "" {
		return
	}
	if !cs.agentChannelReady(sendFn) {
		return
	}
	if !as.ptyOpenSent.CompareAndSwap(false, true) {
		return
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = protocol.TerminalDefaultCols, protocol.TerminalDefaultRows
	} else {
		cols, rows = protocol.ClampTerminalSize(cols, rows)
	}
	reqID := protocol.NewID()
	as.ptyScreen.Resize(cols, rows)
	as.mu.Lock()
	as.ptyReady = false
	as.ptyExited = false
	as.ptyExitCode = 0
	as.ptyError = ""
	as.ptyActiveRequestID = reqID
	as.ptyAgentID = agentID
	as.ptyCwd = cwd
	as.ptyConversationID = convID
	as.ptyModel = model
	as.ptyEffort = effort
	as.ptySentCols = cols
	as.ptySentRows = rows
	if as.ptyResizeTimer != nil {
		as.ptyResizeTimer.Stop()
		as.ptyResizeTimer = nil
	}
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:            protocol.AgentMsgPtyOpen,
		RequestID:       reqID,
		AgentID:         agentID,
		Cwd:             cwd,
		ConversationID:  convID,
		Mode:            mode,
		Model:           model,
		ReasoningEffort: effort,
		Cols:            cols,
		Rows:            rows,
	}); err != nil {
		as.ptyOpenSent.Store(false)
		as.mu.Lock()
		as.ptyError = err.Error()
		as.ptyActiveRequestID = ""
		as.ptyAgentID = ""
		as.ptyCwd = ""
		as.ptyConversationID = ""
		as.ptyModel = ""
		as.ptyEffort = ""
		as.mu.Unlock()
	}
}

func (cs *controllerSession) closeAgentPTY() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	if as.ptyResizeTimer != nil {
		as.ptyResizeTimer.Stop()
		as.ptyResizeTimer = nil
	}
	as.ptyReady = false
	as.ptyActiveRequestID = ""
	as.ptyAgentID = ""
	as.ptyCwd = ""
	as.ptyConversationID = ""
	as.ptyModel = ""
	as.ptyEffort = ""
	as.mu.Unlock()
	as.ptyMouse.reset()
	if !as.ptyOpenSent.Swap(false) {
		return
	}
	if as.reconnectingReplace.Load() {
		// Leave the host's 90s parked PTY alive so the replacement reconnected
		// tab can seamlessly reclaim it via AgentMsgPtyOpen.
		return
	}
	_ = cs.sendAgentMsg(protocol.AgentMessage{Type: protocol.AgentMsgPtyClose})
}

// exitAgentPTY explicitly terminates the active Agent PTY session at user request
// and returns to Chat Stream view when the selected agent supports streaming.
func (cs *controllerSession) exitAgentPTY() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	cs.closeAgentPTY()
	as.ptySelection.clear()
	as.mu.Lock()
	as.ptyExited = true
	as.ptyExitCode = 0
	as.ptyError = ""
	as.ptyReady = false
	desc := findAgentDescriptor(as.agents, as.selectedAgentID)
	if desc == nil || desc.SupportsStream {
		as.viewMode = 0
		as.composerFocusPending = true
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) restartAgentPTY() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	cs.closeAgentPTY()
	as.ptySelection.clear()
	as.ptyScreen.Clear()
	as.mu.Lock()
	as.ptyExited = false
	as.ptyExitCode = 0
	as.ptyError = ""
	as.ptyReady = false
	as.ptyScrollSeq++
	as.mu.Unlock()
	cs.openAgentPTY()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) updateAgentPtyViewport(cols, rows int) {
	as := cs.ensureAgentState()
	if as == nil || cols <= 0 || rows <= 0 {
		return
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	as.mu.Lock()
	as.ptyDesiredCols = cols
	as.ptyDesiredRows = rows
	ready := as.ptyReady && !as.ptyExited
	same := cols == as.ptySentCols && rows == as.ptySentRows
	as.mu.Unlock()
	if !ready || same {
		return
	}
	cs.scheduleAgentPtyResize(cols, rows)
}

func (cs *controllerSession) scheduleAgentPtyResize(cols, rows int) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	as.mu.Lock()
	delay := as.ptyResizeDelay
	if delay <= 0 {
		delay = agentPtyResizeDebounce
	}
	if as.ptyResizeTimer != nil {
		as.ptyResizeTimer.Stop()
	}
	as.ptyResizeTimer = time.AfterFunc(delay, func() {
		if cs.closed.Load() {
			return
		}
		as.mu.Lock()
		as.ptyResizeTimer = nil
		if !as.ptyReady || as.ptyExited {
			as.mu.Unlock()
			return
		}
		c, r := as.ptyDesiredCols, as.ptyDesiredRows
		if c <= 0 || r <= 0 {
			c, r = cols, rows
		}
		c, r = protocol.ClampTerminalSize(c, r)
		if c == as.ptySentCols && r == as.ptySentRows {
			as.mu.Unlock()
			return
		}
		as.ptySentCols = c
		as.ptySentRows = r
		as.mu.Unlock()
		as.ptyScreen.Resize(c, r)
		_ = cs.sendAgentMsg(protocol.AgentMessage{
			Type: protocol.AgentMsgPtyResize,
			Cols: c,
			Rows: r,
		})
	})
	as.mu.Unlock()
}

func (cs *controllerSession) handleAgentPtyInput(ev ui.InputEvent) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(as.ptyScreen)
	if as.ptySelection.handleSelectionInput(ev, as.ptyInput.effectiveGOOS(), lines, cs.copyAgentText) {
		return true
	}
	as.mu.Lock()
	active := as.ptyReady && !as.ptyExited
	as.mu.Unlock()
	if !active {
		return false
	}
	data, isPaste, handled := as.ptyInput.encode(ev, as.ptyScreen.ApplicationCursorKeys())
	if !handled {
		return false
	}
	if isPaste {
		as.ptySelection.clear()
		cs.pasteToAgentPty()
		return true
	}
	if len(data) > 0 {
		as.ptySelection.clear()
		cs.sendAgentPtyBytes(data)
	}
	return true
}

func (cs *controllerSession) sendAgentPtyBytes(raw []byte) {
	if cs == nil || len(raw) == 0 {
		return
	}
	for len(raw) > 0 {
		n := len(raw)
		if n > protocol.AgentMaxPtyChunk {
			n = protocol.AgentMaxPtyChunk
		}
		chunk := raw[:n]
		raw = raw[n:]
		if err := cs.sendAgentMsg(protocol.AgentMessage{
			Type: protocol.AgentMsgPtyInput,
			Data: protocol.EncodeAgentPtyData(chunk),
		}); err != nil {
			as := cs.ensureAgentState()
			if as != nil {
				as.mu.Lock()
				as.ptyError = err.Error()
				as.mu.Unlock()
				cs.updateSessionUI(func() {})
			}
			return
		}
	}
}

func (cs *controllerSession) sendAgentPtySpecialKey(key string) {
	as := cs.ensureAgentState()
	appCursor := as != nil && as.ptyScreen != nil && as.ptyScreen.ApplicationCursorKeys()
	if seq, ok := lookupTerminalSpecialKeySeq(key, appCursor); ok {
		cs.sendAgentPtyBytes([]byte(seq))
	}
}

func (cs *controllerSession) setAgentPtyDraft(val string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ptyDraft = val
	as.mu.Unlock()
}

func (cs *controllerSession) submitAgentPtyDraft() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cmd := as.ptyDraft
	as.ptyDraft = ""
	as.mu.Unlock()
	cs.sendAgentPtyBytes(terminal.FormatCommandInput(cmd))
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) pasteToAgentPty() {
	kind, data, err := terminalClipboardRead()
	if err != nil || kind != clipboard.KindText || len(data) == 0 {
		return
	}
	as := cs.ensureAgentState()
	bracketed := as != nil && as.ptyScreen != nil && as.ptyScreen.BracketedPaste()
	cs.sendAgentPtyBytes(terminal.FormatPasteInput(data, bracketed))
}

func (cs *controllerSession) clearAgentPtyScreen() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.ptySelection.clear()
	as.ptyScreen.Clear()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) copyAgentPtyOutput() {
	as := cs.ensureAgentState()
	if as == nil || as.ptyScreen == nil {
		return
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(as.ptyScreen)
	if selected := as.ptySelection.selectedText(lines); selected != "" {
		cs.copyAgentText(selected)
		return
	}
	allLines, _, _, _, _, _ := as.ptyScreen.Snapshot()
	txt := strings.TrimRight(strings.Join(allLines, "\n"), "\n ")
	if txt == "" {
		return
	}
	cs.copyAgentText(txt)
}

func (cs *controllerSession) agentSnapshot() uibridge.AgentSessionState {
	if cs == nil || cs.agent == nil || !cs.agent.active.Load() {
		return uibridge.AgentSessionState{}
	}
	as := cs.agent
	ptyStyledLines, ptyLines, curRow, curCol, ptyTitle := windowedTerminalSnapshot(as.ptyScreen)
	ptySel := as.ptySelection.snapshot()

	as.mu.Lock()
	defer as.mu.Unlock()
	cs.loadAgentSidebarPrefsLocked(as)

	agents := make([]uibridge.AgentOption, 0, len(as.agents))
	for _, a := range as.agents {
		slashCmds := make([]uibridge.AgentSlashCommand, 0, len(a.SlashCommands))
		for _, sc := range a.SlashCommands {
			slashCmds = append(slashCmds, uibridge.AgentSlashCommand{
				Command:     sc.Command,
				Description: sc.Description,
				Scope:       "cli",
			})
		}
		models := make([]uibridge.AgentModelOption, 0, len(a.Models))
		for _, m := range a.Models {
			models = append(models, uibridge.AgentModelOption{
				ID:               m.ID,
				Label:            m.Label,
				Description:      m.Description,
				SupportedEfforts: append([]string(nil), m.SupportedEfforts...),
				DefaultEffort:    m.DefaultEffort,
			})
		}
		agents = append(agents, uibridge.AgentOption{
			ID:               a.ID,
			Name:             a.Name,
			Kind:             a.Kind,
			Version:          a.Version,
			Available:        a.Available,
			Disabled:         a.Disabled,
			StatusReason:     a.StatusReason,
			SupportsStream:   a.SupportsStream,
			SupportsPty:      a.SupportsPty,
			SupportsACP:      a.SupportsACP,
			SupportsImages:   a.SupportsImages,
			InstallHint:      a.InstallHint,
			Custom:           a.Custom,
			CustomMode:       a.CustomMode,
			Modes:            append([]string(nil), a.Modes...),
			DefaultMode:      a.DefaultMode,
			Models:           models,
			DefaultModel:     a.DefaultModel,
			ReasoningEfforts: append([]string(nil), a.ReasoningEfforts...),
			DefaultEffort:    a.DefaultEffort,
			SlashCommands:    slashCmds,
		})
	}
	discovered := make([]uibridge.AgentDiscoveredWorkspaceOption, 0, len(as.discoveredWorkspaces))
	for _, ws := range as.discoveredWorkspaces {
		discovered = append(discovered, uibridge.AgentDiscoveredWorkspaceOption{
			Path:         ws.Path,
			AgentIDs:     append([]string(nil), ws.AgentIDs...),
			Allowed:      ws.Allowed,
			SessionCount: ws.SessionCount,
			LastUsedAt:   ws.LastUsedAt,
		})
	}
	dirs := make([]uibridge.AgentDirItem, 0, len(as.dirEntries))
	for _, d := range as.dirEntries {
		dirs = append(dirs, uibridge.AgentDirItem{
			Name:        d.Name,
			Path:        d.Path,
			HasChildren: d.HasChildren,
		})
	}
	convStatuses := as.computeConversationLiveStatusesLocked()
	hist := make([]uibridge.AgentHistoryOption, 0, len(as.recentSessions))
	for _, h := range as.recentSessions {
		lbl := ""
		if h.UpdatedAt > 0 {
			lbl = time.Unix(h.UpdatedAt, 0).Local().Format("01-02 15:04")
		}
		hist = append(hist, uibridge.AgentHistoryOption{
			AgentID:        h.AgentID,
			Cwd:            h.Cwd,
			ConversationID: h.ConversationID,
			Title:          h.Title,
			UpdatedAt:      h.UpdatedAt,
			UpdatedLabel:   lbl,
			Source:         h.Source,
			Origin:         h.Origin,
			Archived:       h.Archived,
			Pinned:         h.Pinned,
			LiveStatus:     convStatuses[strings.TrimSpace(h.ConversationID)],
		})
	}
	msgs := make([]uibridge.AgentChatMessageState, 0, len(as.messages))
	for _, m := range as.messages {
		tools := make([]uibridge.AgentToolCardState, 0, len(m.tools))
		for _, tc := range m.tools {
			tools = append(tools, uibridge.AgentToolCardState{
				ID:          tc.id,
				Name:        tc.name,
				Summary:     tc.summary,
				Output:      tc.output,
				Status:      tc.status,
				Expanded:    tc.expanded,
				UserToggled: tc.userToggled,
				FullOutput:  tc.fullOutput,
			})
		}
		blocks := make([]uibridge.AgentMessageBlock, 0, len(m.blocks))
		for _, blk := range m.blocks {
			blocks = append(blocks, uibridge.AgentMessageBlock{
				Kind:       blk.kind,
				Text:       blk.text,
				ToolID:     blk.toolID,
				ApprovalID: blk.approvalID,
				QuestionID: blk.questionID,
			})
		}
		var blockExpandedCopy map[string]bool
		if len(m.blockExpanded) > 0 {
			blockExpandedCopy = make(map[string]bool, len(m.blockExpanded))
			for k, v := range m.blockExpanded {
				blockExpandedCopy[k] = v
			}
		}
		var approvalsExpandedCopy map[string]bool
		if len(m.approvalsExpanded) > 0 {
			approvalsExpandedCopy = make(map[string]bool, len(m.approvalsExpanded))
			for k, v := range m.approvalsExpanded {
				if v {
					approvalsExpandedCopy[k] = true
				}
			}
		}
		approvalCopy := cloneApprovalState(m.approval)
		var approvalsCopy []uibridge.AgentApprovalState
		if len(m.approvals) > 0 {
			approvalsCopy = make([]uibridge.AgentApprovalState, 0, len(m.approvals))
			for _, ap := range m.approvals {
				if cp := cloneApprovalState(ap); cp != nil {
					approvalsCopy = append(approvalsCopy, *cp)
				}
			}
		}
		var questionsCopy []uibridge.AgentQuestionState
		if len(m.questions) > 0 {
			questionsCopy = make([]uibridge.AgentQuestionState, 0, len(m.questions))
			for _, q := range m.questions {
				if cp := cloneQuestionState(q); cp != nil {
					questionsCopy = append(questionsCopy, *cp)
				}
			}
		}
		var hintCopy *uibridge.AgentEscalateHintState
		if m.escalateHint != nil {
			cp := *m.escalateHint
			hintCopy = &cp
		}
		elapsedMs := int64(0)
		if m.streaming && !m.startedAt.IsZero() {
			elapsedMs = time.Since(m.startedAt).Milliseconds()
		}
		msgs = append(msgs, uibridge.AgentChatMessageState{
			ID:                  m.id,
			Role:                m.role,
			AgentID:             m.agentID,
			AgentName:           m.agentName,
			Text:                m.text,
			Attachments:         append([]uibridge.AgentAttachmentState(nil), m.attachments...),
			Thinking:            m.thinking,
			ThinkingExpanded:    m.thinkingExpanded,
			ThinkingUserToggled: m.thinkingUserToggled,
			Tools:               tools,
			ToolsExpanded:       m.toolsExpanded,
			ToolsUserToggled:    m.toolsUserToggled,
			Blocks:              blocks,
			BlockExpanded:       blockExpandedCopy,
			Streaming:           m.streaming,
			ActivePhase:         m.activePhase,
			ElapsedMs:           elapsedMs,
			Cancelled:           m.cancelled,
			Model:               m.model,
			StatusText:          m.statusText,
			ErrorText:           m.errorText,
			DurationMs:          m.durationMs,
			InputTokens:         m.inputTokens,
			OutputTokens:        m.outputTokens,
			CheckpointID:        m.checkpointID,
			ChangedFiles:        m.changedFiles,
			Additions:           m.additions,
			Deletions:           m.deletions,
			Approval:            approvalCopy,
			Approvals:           approvalsCopy,
			ApprovalsExpanded:   approvalsExpandedCopy,
			Questions:           questionsCopy,
			Artifacts:           append([]uibridge.AgentArtifactState(nil), m.artifacts...),
			EscalateHint:        hintCopy,
		})
	}
	pendingAtts := make([]uibridge.AgentAttachmentState, 0, len(as.pendingAttachments))
	for _, att := range as.pendingAttachments {
		pendingAtts = append(pendingAtts, att.toBridge())
	}
	chatFollow := false
	chatForce := false
	chatAutoFollow := true
	chatHasNew := false
	composerFocusReq := false
	composerSyncReq := false
	if as.viewMode == 0 {
		chatFollow = as.chatScrollSeq != as.chatScrollAppliedSeq
		as.chatScrollAppliedSeq = as.chatScrollSeq
		chatForce = as.chatForceScrollBottom
		as.chatForceScrollBottom = false
		if as.scrollToMessageID == "" {
			chatAutoFollow, chatHasNew = as.chatScrollTracker.Sync(&as.chatScroll, chatFollow, chatForce)
		} else {
			chatAutoFollow = as.chatScrollTracker.AutoFollow
			chatHasNew = as.chatScrollTracker.HasNewOutput
		}
		noModalOpen := !as.dirPickerOpen && !as.historyOpen && !as.modelPickerOpen && !as.effortPickerOpen
		if as.composerFocusPending && noModalOpen {
			composerFocusReq = true
			as.composerFocusPending = false
		}
		if as.composerSyncPending && noModalOpen {
			composerSyncReq = true
			as.composerSyncPending = false
		}
	}
	ptyFollow := false
	ptyFocusReq := false
	if as.viewMode == 1 && as.ptyReady {
		ptyFollow = as.ptyScrollSeq != as.ptyScrollAppliedSeq
		as.ptyScrollAppliedSeq = as.ptyScrollSeq
		if as.ptyFocusPending && !as.dirPickerOpen && !as.historyOpen && !as.modelPickerOpen && !as.effortPickerOpen {
			ptyFocusReq = true
			as.ptyFocusPending = false
		}
	}
	collapsedCopy := make(map[string]bool, len(as.sidebarCollapsed))
	for k, v := range as.sidebarCollapsed {
		if v {
			collapsedCopy[k] = true
		}
	}
	showAllCopy := make(map[string]bool, len(as.sidebarShowAll))
	for k, v := range as.sidebarShowAll {
		if v {
			showAllCopy[k] = true
		}
	}
	scrollToMsgID := as.scrollToMessageID
	as.scrollToMessageID = ""
	activeTimelineMsgID := as.activeTimelineMsgID
	sbWidth := as.sidebarWidth
	if sbWidth <= 0 && cs.app != nil {
		sbWidth = cs.app.agentSidebarWidth()
	}
	sbWidth = uibridge.ClampAgentSidebarWidth(sbWidth)
	var overviewExpandedCopy map[string]bool
	if len(as.overviewExpanded) > 0 {
		overviewExpandedCopy = make(map[string]bool, len(as.overviewExpanded))
		for k, v := range as.overviewExpanded {
			overviewExpandedCopy[k] = v
		}
	}
	ptyAlive := as.ptyOpenSent.Load() && !as.ptyExited
	ptyMouseTracking := as.ptyScreen != nil && as.ptyScreen.MouseMode() != terminal.MouseModeNone
	out := uibridge.AgentSessionState{
		Active:                 true,
		Ready:                  as.ready.Load(),
		CatalogLoaded:          as.catalogLoaded,
		ViewMode:               as.viewMode,
		Agents:                 agents,
		SelectedAgentID:        as.selectedAgentID,
		SelectedMode:           as.selectedMode,
		SelectedModel:          as.currentSelectedModelLocked(),
		SelectedEffort:         as.currentSelectedEffortLocked(),
		ModelPickerOpen:        as.modelPickerOpen,
		ModelQuery:             as.modelQuery,
		EffortPickerOpen:       as.effortPickerOpen,
		AllowedRoots:           append([]string(nil), as.allowedRoots...),
		DiscoveredWorkspaces:   discovered,
		CanManageRoots:         as.canManageRoots,
		RemoteRootDraft:        as.remoteRootDraft,
		CurrentCwd:             as.currentCwd,
		BrowseDir:              as.browseDir,
		DirEntries:             dirs,
		DirPickerOpen:          as.dirPickerOpen,
		WorkspaceQuery:         as.workspaceQuery,
		SidebarOpen:            as.sidebarOpen,
		SidebarWidth:           sbWidth,
		SidebarHideEmpty:       as.sidebarHideEmpty,
		ArchiveFilter:          as.archiveFilter,
		OverviewOpen:           as.overviewOpen,
		OverviewExpanded:       overviewExpandedCopy,
		SidebarAddRootOpen:     as.sidebarAddRootOpen,
		SidebarQuery:           as.sidebarQuery,
		SidebarCollapsedGroups: collapsedCopy,
		SidebarExpandedAll:     showAllCopy,
		HistoryOpen:            as.historyOpen,
		HistoryScope:           as.historyScope,
		HistoryOrigin:          as.historyOrigin,
		HistoryQuery:           as.historyQuery,
		ConversationID:         as.conversationID,
		RecentSessions:         hist,
		Messages:               msgs,
		PendingAttachments:     pendingAtts,
		Draft:                  as.draft,
		IMEComposing:           cs.isAgentComposerIMEComposing(),
		ComposerHandle:         &as.composerHandle,
		ComposerFocusRequested: composerFocusReq,
		ComposerSyncPending:    composerSyncReq,
		Running:                as.activeRunID != "",
		ExternalInProgress:     as.externalInProgress && as.activeRunID == "",
		StatusBanner:           as.statusBanner,
		ErrorText:              as.errText,
		ConversationStatuses:   convStatuses,
		Cockpit:                cs.cockpitSnapshotLocked(as),
		PtyAlive:               ptyAlive,
		PtyReady:               as.ptyReady,
		PtyMouseTracking:       ptyMouseTracking,
		PtyModel:               as.ptyModel,
		PtyEffort:              as.ptyEffort,
		PtyTitle:               ptyTitle,
		PtyLines:               ptyLines,
		PtyStyledLines:         ptyStyledLines,
		PtySelection:           ptySel,
		PtyCurRow:              curRow,
		PtyCurCol:              curCol,
		PtyDraft:               as.ptyDraft,
		PtyExited:              as.ptyExited,
		PtyExitCode:            as.ptyExitCode,
		PtyError:               as.ptyError,
		PtyHandle:              &as.ptyHandle,
		PtyFocusRequested:      ptyFocusReq,
		ChatScroll:             &as.chatScroll,
		PtyScroll:              &as.ptyScroll,
		ChatScrollFollow:       chatFollow && chatAutoFollow,
		ChatAutoFollow:         chatAutoFollow,
		ChatHasNewOutput:       chatHasNew,
		PtyScrollFollow:        ptyFollow,
		ChatForceToBottom:      chatForce,
		ScrollToMessageID:      scrollToMsgID,
		ActiveTimelineMsgID:    activeTimelineMsgID,
	}
	cs.populateCrewSnapshotLocked(as, &out)
	return out
}

func (a *app) buildN4AgentSessionActions(cs *controllerSession) uibridge.AgentSessionActions {
	return uibridge.AgentSessionActions{
		SelectAgent:           func(id string) { cs.selectAgent(id) },
		SelectMode:            func(m string) { cs.selectAgentMode(m) },
		SelectModel:           func(m string) { cs.selectAgentModel(m) },
		SelectEffort:          func(e string) { cs.selectAgentEffort(e) },
		ToggleModelPicker:     func() { cs.toggleAgentModelPicker() },
		ChangeModelQuery:      func(q string) { cs.setAgentModelQuery(q) },
		ToggleEffortPicker:    func() { cs.toggleAgentEffortPicker() },
		SwitchViewMode:        func(m int) { cs.switchAgentViewMode(m) },
		RefreshCatalog:        func() { cs.refreshAgentCatalog() },
		ToggleDirPicker:       func() { cs.toggleAgentDirPicker() },
		ChangeWorkspaceQuery:  func(v string) { cs.setAgentWorkspaceQuery(v) },
		ToggleSidebar:         func() { cs.toggleAgentSidebar() },
		ResizeSidebar:         func(w float32) { cs.setAgentSidebarWidth(w) },
		ToggleOverview:        func() { cs.toggleAgentOverview() },
		ToggleOverviewSection: func(sec string) { cs.toggleAgentOverviewSection(sec) },
		ScrollToMessage:       func(id string) { cs.scrollToAgentMessage(id) },
		ScrollToBottom:        func() { cs.scrollAgentChatToBottom() },
		ToggleSidebarGroup:    func(p string) { cs.toggleAgentSidebarGroup(p) },
		ToggleSidebarShowAll:  func(p string) { cs.toggleAgentSidebarShowAll(p) },
		SetSidebarShowEmpty:   func(show bool) { cs.setAgentSidebarShowEmpty(show) },
		ToggleSidebarAddRoot:  func() { cs.toggleAgentSidebarAddRoot() },
		ChangeSidebarQuery:    func(v string) { cs.setAgentSidebarQuery(v) },
		NewChatInWorkspace:    func(p string) { cs.startNewAgentChatInWorkspace(p) },
		SelectCwd:             func(p string) { cs.selectAgentCwd(p) },
		BrowseSubdir:          func(p string) { cs.browseAgentSubdirs(p) },
		AuthorizeRoot:         func(p string) { cs.authorizeAgentRoot(p) },
		ChangeRemoteRoot:      func(v string) { cs.setAgentRemoteRootDraft(v) },
		ToggleHistory:         func() { cs.toggleAgentHistory() },
		SetHistoryScope:       func(s int) { cs.setAgentHistoryScope(s) },
		SetHistoryOrigin:      func(o string) { cs.setAgentHistoryOrigin(o) },
		SetArchiveFilter:      func(f string) { cs.setAgentArchiveFilter(f) },
		ChangeHistoryQuery:    func(v string) { cs.setAgentHistoryQuery(v) },
		SelectHistory:         func(agentID, id string) { cs.selectAgentHistoryFor(agentID, id) },
		NewChat:               func() { cs.startNewAgentChat() },
		ChangeDraft:           func(v string) { cs.setAgentDraft(v) },
		DismissComposerMenus:  func() { cs.dismissAgentComposerMenus() },
		SendPrompt:            func() { cs.sendAgentPrompt() },
		SendPromptNow:         func() { cs.sendAgentPromptNow() },
		EnqueuePrompt:         func(v string) bool { return cs.enqueueAgentPromptResult(v) },
		SubmitDraft:           func(v string) bool { return cs.submitAgentDraft(v) },
		ObserveComposerInput:  func(ev ui.InputEvent) { cs.observeAgentComposerInput(ev) },
		IsIMEComposing:        func() bool { return cs.isAgentComposerIMEComposing() },
		CancelRun:             func() { cs.cancelAgentRun() },
		ToggleToolCard:        func(mid, tid string) { cs.toggleAgentToolCard(mid, tid) },
		ToggleToolFullOutput:  func(mid, tid string) { cs.toggleAgentToolFullOutput(mid, tid) },
		ToggleTimelineGroup:   func(mid, gk string) { cs.toggleAgentTimelineGroup(mid, gk) },
		ToggleApprovalsGroup:  func(mid, gk string) { cs.toggleAgentApprovalsGroup(mid, gk) },
		ToggleThinking:        func(mid string) { cs.toggleAgentThinking(mid) },
		CopyText:              func(txt string) { cs.copyAgentText(txt) },
		PickAttachments:       func() { cs.chooseAgentAttachments() },
		PasteClipboardImage:   func() { cs.pasteAgentClipboardImage() },
		AttachClipboardImage:  func(png []byte) { cs.attachAgentClipboardImageBytes(png) },
		AttachLocalFiles:      func(paths []string) { cs.attachAgentLocalFiles(paths) },
		RetryAttachment:       func(id string) { cs.retryAgentAttachment(id) },
		RemoveAttachment:      func(id string) { cs.removeAgentAttachment(id) },
		RetryMessage:          func(mid string) { cs.retryAgentMessage(mid) },
		DismissError:          func() { cs.dismissAgentError() },
		ChangePtyDraft:        func(v string) { cs.setAgentPtyDraft(v) },
		SubmitPtyDraft:        func() { cs.submitAgentPtyDraft() },
		SendPtyKey:            func(k string) { cs.sendAgentPtySpecialKey(k) },
		HandlePtyInput:        func(ev ui.InputEvent) bool { return cs.handleAgentPtyInput(ev) },
		HandlePtyPointer: func(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool {
			return cs.handleAgentPtyPointer(ev, padX, padY, fontSize, lineHeight)
		},
		ResizePty:                  func(cols, rows int) { cs.updateAgentPtyViewport(cols, rows) },
		PastePty:                   func() { cs.pasteToAgentPty() },
		CopyPtyOutput:              func() { cs.copyAgentPtyOutput() },
		SelectAllPty:               func() { cs.selectAllAgentPtyOutput() },
		ClearPty:                   func() { cs.clearAgentPtyScreen() },
		RestartPty:                 func() { cs.restartAgentPTY() },
		ExitPty:                    func() { cs.exitAgentPTY() },
		Cockpit:                    a.buildAgentCockpitActions(cs),
		ToggleCrewMode:             func() { cs.toggleAgentCrewMode() },
		ToggleCrewPool:             func() { cs.toggleAgentCrewPool() },
		ToggleCrewAllowedAgent:     func(id string) { cs.toggleAgentCrewAllowedAgent(id) },
		SetCrewMaxParallel:         func(n int) { cs.setAgentCrewMaxParallel(n) },
		TriggerCrewAction:          func(cid, act, did string) { cs.triggerAgentCrewAction(cid, act, did) },
		SendCrewMessage:            func(cid, did, txt string, intr bool) { cs.sendAgentCrewMessage(cid, did, txt, intr) },
		ResolveCrewGate:            func(cid, gid, res string) { cs.resolveAgentCrewGate(cid, gid, res) },
		InspectCrewWorker:          func(cid, did string) { cs.inspectAgentCrewWorker(cid, did) },
		ExitCrewWorkerInspect:      func() { cs.exitAgentCrewWorkerInspect() },
		PreviewCrewDiff:            func(p string) { cs.previewAgentCrewDiff(p) },
		ToggleCrewDock:             func() { cs.toggleAgentCrewDock() },
		SelectCrewRun:              func(cid string) { cs.selectAgentCrewRun(cid) },
		ToggleCrewWorkerSteer:      func(did string) { cs.toggleAgentCrewWorkerSteer(did) },
		ChangeCrewWorkerSteerDraft: func(did, txt string) { cs.setAgentCrewWorkerSteerDraft(did, txt) },
		ChangeCrewGateDraft:        func(gid, txt string) { cs.setAgentCrewGateDraft(gid, txt) },
	}
}

func formatAgentCwdShort(cwd string) string {
	if lbl := uibridge.ShortPathLabel(cwd); lbl != "" {
		return lbl
	}
	return tr("Select workspace")
}

func (cs *controllerSession) toggleAgentDirPicker() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	var browse string
	as.mu.Lock()
	as.dirPickerOpen = !as.dirPickerOpen
	if as.dirPickerOpen {
		as.historyOpen = false
		if len(as.allowedRoots) == 0 {
			as.browseDir = ""
			as.dirEntries = nil
		} else {
			if as.currentCwd != "" && uibridge.IsPathWithinAnyRoot(as.currentCwd, as.allowedRoots) {
				as.browseDir = as.currentCwd
			} else if as.browseDir == "" || !uibridge.IsPathWithinAnyRoot(as.browseDir, as.allowedRoots) {
				as.browseDir = as.allowedRoots[0]
			}
			browse = as.browseDir
		}
	}
	as.mu.Unlock()
	if browse != "" {
		cs.browseAgentSubdirs(browse)
	} else {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) browseAgentSubdirs(dir string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(dir) == "" {
		return
	}
	trimmed := strings.TrimSpace(dir)
	reqID := protocol.NewID()
	as.mu.Lock()
	if as.browseDir != trimmed {
		as.dirEntries = nil
	}
	as.browseDir = trimmed
	as.dirReqID = reqID
	as.errText = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgListDirs,
		RequestID: reqID,
		Cwd:       trimmed,
	}); err != nil {
		as.mu.Lock()
		as.errText = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentCwd(path string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	var reopenPTY bool
	var closePTY bool
	as.mu.Lock()
	trimmed := strings.TrimSpace(path)
	changed := as.currentCwd != trimmed
	if changed {
		as.detachActiveRunForNavigationLocked()
		as.settleExternalLiveHistoryLocked()
		as.discardVisibleRunsLocked()
		as.messages = nil
		as.statusBanner = ""
		as.stopElapsedTickerLocked()
	}
	as.currentCwd = trimmed
	as.browseDir = trimmed
	as.dirEntries = nil
	as.dirPickerOpen = false
	var cancelUploads []string
	var refreshDiff, refreshGit, refreshWT, refreshCtx bool
	if changed {
		as.clearQueueAndSteerLocked()
		as.externalInProgress = false
		cancelUploads = cs.clearAgentPendingAttachmentsLocked()
		refreshDiff, refreshGit, refreshWT, refreshCtx = as.resetWorkspaceScopedCockpitLocked()
		as.conversationID = ""
		as.historyLoadReqID = ""
		as.historyLoading = false
		as.historyHasMore = false
		as.chatForceScrollBottom = true
		as.chatScrollTracker.AutoFollow = true
		as.chatScrollTracker.HasNewOutput = false
		as.resetCrewNavigationLocked(false)
		if as.viewMode == 1 {
			reopenPTY = true
		} else if as.ptyOpenSent.Load() {
			closePTY = true
		}
	}
	as.mu.Unlock()
	cs.sendCancelUploads(cancelUploads)
	if changed {
		cs.persistAgentLastSession()
		cs.requestAgentHistoryForCurrent()
		cs.refreshOpenWorkspaceCockpit(refreshDiff, refreshGit, refreshWT, refreshCtx)
	}
	if closePTY {
		cs.closeAgentPTY()
	}
	if reopenPTY {
		cs.restartAgentPTY()
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentRemoteRootDraft(val string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.remoteRootDraft = val
	as.mu.Unlock()
}

func (cs *controllerSession) authorizeAgentRoot(path string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	if !as.canManageRoots {
		as.errText = tr("Remote host does not allow authorizing new workspace directories from this session.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	as.pendingAuthorizeCwd = trimmed
	as.pendingAuthorizeReqID = reqID
	as.errText = ""
	as.statusBanner = tr("Authorizing workspace directory on host…")
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgAddRoot,
		RequestID: reqID,
		Cwd:       trimmed,
	}); err != nil {
		as.mu.Lock()
		as.pendingAuthorizeCwd = ""
		as.pendingAuthorizeReqID = ""
		as.statusBanner = ""
		as.errText = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func trimTrailingPathSeps(p string) string {
	s := strings.TrimSpace(p)
	for len(s) > 1 && (strings.HasSuffix(s, "/") || strings.HasSuffix(s, `\`)) {
		if len(s) == 3 && s[1] == ':' {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}

func matchAuthorizedRoot(pending string, prevRoots, nextRoots []string) string {
	target := trimTrailingPathSeps(pending)
	if target == "" || len(nextRoots) == 0 {
		return ""
	}
	for _, r := range nextRoots {
		if strings.EqualFold(trimTrailingPathSeps(r), target) {
			return r
		}
	}
	if uibridge.IsPathWithinAnyRoot(target, nextRoots) {
		return target
	}
	if strings.HasPrefix(target, "~/") || strings.HasPrefix(target, `~\`) {
		suffix := strings.ReplaceAll(target[1:], `\`, "/")
		for _, r := range nextRoots {
			norm := strings.ReplaceAll(trimTrailingPathSeps(r), `\`, "/")
			if strings.HasSuffix(strings.ToLower(norm), strings.ToLower(suffix)) {
				return r
			}
		}
	}
	prevSet := make(map[string]struct{}, len(prevRoots))
	for _, r := range prevRoots {
		prevSet[strings.ToLower(trimTrailingPathSeps(r))] = struct{}{}
	}
	for i := len(nextRoots) - 1; i >= 0; i-- {
		if _, existed := prevSet[strings.ToLower(trimTrailingPathSeps(nextRoots[i]))]; !existed {
			return nextRoots[i]
		}
	}
	return ""
}

func (cs *controllerSession) requestAgentHistoryForCurrent() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	agentID := strings.TrimSpace(as.selectedAgentID)
	as.historyReqID = reqID
	as.historyReqAgentID = agentID
	as.mu.Unlock()
	_ = cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHistoryList,
		RequestID: reqID,
		AgentID:   agentID,
		Limit:     100,
	})
}

func (cs *controllerSession) setAgentHistoryScope(scope int) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	if scope != 1 {
		scope = 0
	}
	as.mu.Lock()
	as.historyScope = scope
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentHistoryOrigin(origin string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	norm := strings.ToLower(strings.TrimSpace(origin))
	if norm != "cli" && norm != "client" && norm != "deskpeer" {
		norm = ""
	}
	as.mu.Lock()
	as.historyOrigin = norm
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentHistoryQuery(val string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.historyQuery = val
	as.mu.Unlock()
}

func (cs *controllerSession) setAgentWorkspaceQuery(val string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.workspaceQuery = val
	as.mu.Unlock()
}

func (cs *controllerSession) toggleAgentHistory() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	var open bool
	as.mu.Lock()
	as.historyOpen = !as.historyOpen
	open = as.historyOpen
	if open {
		as.dirPickerOpen = false
	}
	as.mu.Unlock()
	if open {
		cs.requestAgentHistoryForCurrent()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentHistory(convID string) {
	cs.selectAgentHistoryFor("", convID)
}

func (cs *controllerSession) selectAgentHistoryFor(agentID, convID string) {
	as := cs.ensureAgentState()
	trimmedConvID := strings.TrimSpace(convID)
	if as == nil || trimmedConvID == "" {
		return
	}
	targetAgent := strings.TrimSpace(agentID)
	var cancelUploads []string
	var reopenPTY bool
	var closePTY bool
	var loadReqID string
	var loadAgentID string
	var loadCwd string
	var loadConvID string
	var reattachTaskID string
	var refreshDiff, refreshGit, refreshWT, refreshCtx bool
	as.mu.Lock()
	if h, ok := as.lookupOrSynthesizeHistoryItemLocked(targetAgent, trimmedConvID); ok {
		if as.viewMode == 0 &&
			as.activeRunID != "" &&
			as.conversationID == h.ConversationID &&
			(h.AgentID == "" || strings.EqualFold(as.selectedAgentID, h.AgentID)) &&
			as.findMessageByRunLocked(as.activeRunID) != nil {
			as.historyOpen = false
			as.errText = ""
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		var desc *protocol.AgentDescriptor
		if h.AgentID != "" {
			desc = findAgentDescriptor(as.agents, h.AgentID)
			if desc == nil || !agentDescriptorSelectable(*desc) {
				name := h.AgentID
				if desc != nil && strings.TrimSpace(desc.Name) != "" {
					name = desc.Name
				}
				if desc != nil && strings.TrimSpace(desc.StatusReason) != "" {
					as.errText = trf("Cannot resume session: %s (%s).", name, strings.TrimSpace(desc.StatusReason))
				} else {
					as.errText = trf("Cannot resume session: %s is currently disabled or unavailable on the host.", name)
				}
				as.mu.Unlock()
				cs.updateSessionUI(func() {})
				return
			}
		}
		if strings.TrimSpace(h.Cwd) != "" && len(as.allowedRoots) > 0 && !uibridge.IsPathWithinAnyRoot(h.Cwd, as.allowedRoots) {
			if as.canManageRoots {
				as.remoteRootDraft = h.Cwd
				as.errText = trf("Workspace directory is not authorized yet: %s. Authorize it in the workspace picker to resume this conversation.", h.Cwd)
			} else {
				as.errText = trf("Cannot resume session: workspace directory %s is not in the host's allowed directories.", h.Cwd)
			}
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		if strings.TrimSpace(h.Cwd) != "" && len(as.allowedRoots) == 0 {
			if as.canManageRoots {
				as.remoteRootDraft = h.Cwd
				as.errText = trf("Workspace directory is not authorized yet: %s. Authorize it in the workspace picker to resume this conversation.", h.Cwd)
			} else {
				as.errText = trf("Cannot resume session: workspace directory %s is not in the host's allowed directories.", h.Cwd)
			}
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		as.detachActiveRunForNavigationLocked()
		as.settleExternalLiveHistoryLocked()
		as.clearQueueAndSteerLocked()
		as.externalInProgress = false
		cancelUploads = cs.clearAgentPendingAttachmentsLocked()
		as.discardVisibleRunsLocked()
		as.stopElapsedTickerLocked()
		as.activeWorktreePath = ""
		as.activeWorktreeBranch = ""
		if h.AgentID != "" {
			as.selectedAgentID = h.AgentID
		}
		if h.Cwd != "" {
			cwdChanged := as.currentCwd != h.Cwd
			as.currentCwd = h.Cwd
			as.browseDir = h.Cwd
			as.dirEntries = nil
			if cwdChanged {
				refreshDiff, refreshGit, refreshWT, refreshCtx = as.resetWorkspaceScopedCockpitLocked()
			}
		}
		if desc == nil {
			desc = findAgentDescriptor(as.agents, as.selectedAgentID)
		}
		if desc != nil {
			as.selectedMode = resolveAgentMode(*desc, "")
			if !desc.SupportsStream && desc.SupportsPty {
				as.viewMode = 1
				reopenPTY = true
			} else if !desc.SupportsPty && desc.SupportsStream && as.viewMode == 1 {
				as.viewMode = 0
				closePTY = true
			} else if as.viewMode == 1 {
				reopenPTY = true
			}
		} else if as.viewMode == 1 {
			reopenPTY = true
		}
		if !reopenPTY && !closePTY && as.ptyOpenSent.Load() {
			closePTY = true
		}
		as.conversationID = h.ConversationID
		as.clearConversationUnreadDoneLocked(h.ConversationID)
		as.resetCrewNavigationLocked(false)
		title := uibridge.FormatAgentSessionTitle(h.Title, h.ConversationID, tr)
		loadReqID = protocol.NewID()
		loadAgentID = as.selectedAgentID
		loadCwd = as.currentCwd
		loadConvID = h.ConversationID
		as.historyLoadReqID = loadReqID
		as.historyLoading = true
		as.historyHasMore = false
		as.messages = nil
		as.errText = ""
		as.statusBanner = trf("Resuming session: %s", title)
		as.historyOpen = false
		as.chatForceScrollBottom = true
		as.chatScrollTracker.AutoFollow = true
		as.chatScrollTracker.HasNewOutput = false
		reattachTaskID = cs.prepareReattachForConversationLocked(as, loadAgentID, loadConvID)
	}
	as.mu.Unlock()
	cs.sendCancelUploads(cancelUploads)
	if loadConvID != "" {
		cs.persistAgentLastSession()
		if err := cs.sendAgentMsg(protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryLoad,
			RequestID:      loadReqID,
			AgentID:        loadAgentID,
			Cwd:            loadCwd,
			ConversationID: loadConvID,
			Limit:          40,
		}); err != nil {
			as.mu.Lock()
			if as.historyLoadReqID == loadReqID {
				as.historyLoadReqID = ""
				as.historyLoading = false
			}
			as.mu.Unlock()
		}
		if reattachTaskID != "" {
			_ = cs.sendAgentMsg(protocol.AgentMessage{
				Type:      protocol.AgentMsgTaskSubscribe,
				RequestID: "tsub-" + protocol.NewID()[:8],
				TaskID:    reattachTaskID,
				SinceSeq:  0,
			})
		}
		cs.refreshOpenWorkspaceCockpit(refreshDiff, refreshGit, refreshWT, refreshCtx)
	}
	if closePTY {
		cs.closeAgentPTY()
		cs.updateSessionUI(func() {})
		return
	}
	if reopenPTY {
		cs.restartAgentPTY()
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) startNewAgentChat() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.detachActiveRunForNavigationLocked()
	as.settleExternalLiveHistoryLocked()
	as.clearQueueAndSteerLocked()
	as.externalInProgress = false
	cancelUploads := cs.clearAgentPendingAttachmentsLocked()
	as.discardVisibleRunsLocked()
	as.stopElapsedTickerLocked()
	as.activeWorktreePath = ""
	as.activeWorktreeBranch = ""
	inPTY := as.viewMode == 1
	closeBgPTY := !inPTY && as.ptyOpenSent.Load()
	as.conversationID = ""
	as.historyLoadReqID = ""
	as.historyLoading = false
	as.historyHasMore = false
	as.messages = nil
	as.statusBanner = ""
	as.errText = ""
	as.historyOpen = false
	as.chatForceScrollBottom = true
	as.chatScrollTracker.AutoFollow = true
	as.chatScrollTracker.HasNewOutput = false
	as.resetCrewNavigationLocked(true)
	as.mu.Unlock()
	cs.persistAgentLastSession()
	cs.sendCancelUploads(cancelUploads)
	if closeBgPTY {
		cs.closeAgentPTY()
	}
	if inPTY {
		cs.restartAgentPTY()
		return
	}
	cs.updateSessionUI(func() {})
}
