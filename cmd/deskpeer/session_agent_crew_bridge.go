package main

import (
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) populateCrewSnapshotLocked(as *sessionAgentState, st *uibridge.AgentSessionState) {
	if as == nil || st == nil {
		return
	}
	cr := as.ensureCrewLocked()
	reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
	sanitizeCrewTargetsLocked(cr)
	st.SupportsCrew = cr.supportsCrew
	st.CrewModeEnabled = cr.modeEnabled
	st.CrewAllowedAgents = append([]string(nil), cr.allowedAgents...)
	st.CrewMaxParallel = clampCrewMaxParallel(cr.maxParallel)
	st.CrewPoolOpen = cr.poolOpen
	st.CrewDockCollapsed = cr.dockCollapsed

	if len(cr.crews) == 0 {
		return
	}
	views := make([]uibridge.AgentCrewViewState, 0, len(cr.crews))
	activeIdx := -1
	for _, sum := range cr.crews {
		isActive := cr.activeCrewID != "" && sum.CrewID == cr.activeCrewID
		if !isActive && !crewMatchesWorkspace(sum.Cwd, as.currentCwd) {
			continue
		}
		v := buildCrewViewStateLocked(as, cr, sum)
		if isActive {
			activeIdx = len(views)
		}
		views = append(views, v)
	}
	st.Crews = views
	if activeIdx >= 0 && activeIdx < len(views) {
		cp := views[activeIdx]
		st.ActiveCrew = &cp
	}
	if cr.inspectingDispatchID != "" {
		targetCrewID := nonEmptyString(cr.inspectingCrewID, cr.activeCrewID)
		for i := range views {
			if targetCrewID != "" && views[i].CrewID != targetCrewID {
				continue
			}
			for j := range views[i].Workers {
				if views[i].Workers[j].DispatchID == cr.inspectingDispatchID {
					wcp := views[i].Workers[j]
					st.InspectingCrewWorker = &wcp
					return
				}
			}
		}
	}
}

func buildCrewViewStateLocked(
	as *sessionAgentState,
	cr *agentCrewState,
	sum protocol.AgentCrewRunSummary,
) uibridge.AgentCrewViewState {
	coordName := strings.TrimSpace(sum.CoordinatorName)
	if coordName == "" && strings.TrimSpace(sum.CoordinatorID) != "" {
		if desc := findAgentDescriptor(as.agents, sum.CoordinatorID); desc != nil && strings.TrimSpace(desc.Name) != "" {
			coordName = strings.TrimSpace(desc.Name)
		} else {
			coordName = strings.TrimSpace(sum.CoordinatorID)
		}
	}
	tasks := make([]uibridge.AgentCrewTaskViewState, 0, len(sum.Tasks))
	completed := 0
	for _, t := range sum.Tasks {
		if strings.EqualFold(strings.TrimSpace(t.Status), protocol.AgentCrewTaskStatusCompleted) {
			completed++
		}
		tasks = append(tasks, uibridge.AgentCrewTaskViewState{
			TaskID:             t.TaskID,
			Title:              t.Title,
			Spec:               t.Spec,
			Deps:               append([]string(nil), t.Deps...),
			AssignedDispatchID: t.AssignedDispatchID,
			AgentID:            t.AgentID,
			Role:               t.Role,
			Status:             t.Status,
			ProgressNote:       t.ProgressNote,
			Result:             t.Result,
			FailureCount:       t.FailureCount,
			CircuitBroken:      t.CircuitBroken,
		})
	}
	workers, runningWorkers := buildCrewWorkerViewStatesLocked(as, cr, sum.Workers)
	gates := make([]uibridge.AgentCrewGateViewState, 0, len(sum.Gates))
	for _, g := range sum.Gates {
		gates = append(gates, uibridge.AgentCrewGateViewState{
			GateID:      g.GateID,
			TaskID:      g.TaskID,
			DispatchID:  g.DispatchID,
			WorkerLabel: g.WorkerLabel,
			Question:    g.Question,
			Options:     append([]string(nil), g.Options...),
			Status:      g.Status,
			Resolution:  g.Resolution,
			ReplyDraft:  cr.gateDrafts[g.GateID],
		})
	}
	return uibridge.AgentCrewViewState{
		CrewID:            sum.CrewID,
		Objective:         sum.Objective,
		CoordinatorID:     sum.CoordinatorID,
		CoordinatorName:   coordName,
		CoordinatorTaskID: sum.CoordinatorTaskID,
		ConversationID:    sum.ConversationID,
		AllowedAgents:     append([]string(nil), sum.AllowedAgents...),
		Cwd:               sum.Cwd,
		BaseRef:           sum.BaseRef,
		IntegrationPath:   sum.IntegrationPath,
		IntegrationBranch: sum.IntegrationBranch,
		MergeClean:        sum.MergeClean,
		ConflictFiles:     append([]string(nil), sum.ConflictFiles...),
		TotalChangedFiles: sum.TotalChangedFiles,
		TotalAdditions:    sum.TotalAdditions,
		TotalDeletions:    sum.TotalDeletions,
		CheckpointID:      sum.CheckpointID,
		Status:            sum.Status,
		StatusNote:        sum.StatusNote,
		MaxParallel:       clampCrewMaxParallel(sum.MaxParallel),
		NeedsYouCount:     sum.NeedsYouCount,
		CompletedTasks:    completed,
		TotalTasks:        len(tasks),
		RunningWorkers:    runningWorkers,
		Tasks:             tasks,
		Workers:           workers,
		Gates:             gates,
		ErrorText:         sum.Error,
	}
}

func buildCrewWorkerViewStatesLocked(
	as *sessionAgentState,
	cr *agentCrewState,
	src []protocol.AgentCrewWorker,
) ([]uibridge.AgentCrewWorkerViewState, int) {
	workers := make([]uibridge.AgentCrewWorkerViewState, 0, len(src))
	runningWorkers := 0
	for _, w := range src {
		if strings.EqualFold(strings.TrimSpace(w.Lifecycle), protocol.AgentCrewWorkerLifecycleRunning) {
			runningWorkers++
		}
		agName := strings.TrimSpace(w.AgentName)
		if agName == "" && strings.TrimSpace(w.AgentID) != "" {
			if desc := findAgentDescriptor(as.agents, w.AgentID); desc != nil && strings.TrimSpace(desc.Name) != "" {
				agName = strings.TrimSpace(desc.Name)
			} else {
				agName = strings.TrimSpace(w.AgentID)
			}
		}
		taskID := nonEmptyString(strings.TrimSpace(w.BackgroundTaskID), strings.TrimSpace(w.TaskID))
		var apState *uibridge.AgentApprovalState
		if w.PendingApproval != nil {
			apState = approvalStateFromProtocol(taskID, "", w.PendingApproval)
			if apState != nil && apState.Decision == "" {
				if res, ok := cr.resolvedApprovals[apState.ID]; ok {
					apState.Decision = res.decision
					apState.OptionID = res.optionID
				}
			}
		}
		var qState *uibridge.AgentQuestionState
		if w.PendingQuestion != nil {
			if cached, ok := cr.workerQuestions[strings.TrimSpace(w.PendingQuestion.ID)]; ok && cached != nil {
				qState = cloneQuestionState(cached)
			} else {
				qState = questionStateFromProtocol(taskID, "", w.PendingQuestion)
			}
		}
		updatedLbl := ""
		if w.UpdatedAt > 0 {
			updatedLbl = time.Unix(w.UpdatedAt, 0).Local().Format("15:04:05")
		}
		workers = append(workers, uibridge.AgentCrewWorkerViewState{
			DispatchID:       w.DispatchID,
			TaskID:           w.TaskID,
			BackgroundTaskID: w.BackgroundTaskID,
			Label:            w.Label,
			Role:             w.Role,
			AgentID:          w.AgentID,
			AgentName:        agName,
			Model:            w.Model,
			WorktreeMode:     w.WorktreeMode,
			WorktreePath:     w.WorktreePath,
			Branch:           w.Branch,
			Lifecycle:        w.Lifecycle,
			Outcome:          w.Outcome,
			KeepOpen:         w.KeepOpen,
			ChangedFiles:     w.ChangedFiles,
			Additions:        w.Additions,
			Deletions:        w.Deletions,
			ProgressNote:     w.ProgressNote,
			LatestMail:       w.LatestMail,
			UpdatedLabel:     updatedLbl,
			ErrorText:        w.Error,
			PendingApproval:  apState,
			PendingQuestion:  qState,
			SteerOpen:        cr.steerDispatchID != "" && cr.steerDispatchID == w.DispatchID,
			SteerDraft:       cr.steerDrafts[w.DispatchID],
		})
	}
	return workers, runningWorkers
}

func (cs *controllerSession) startAgentCrewFromPromptLocked(
	as *sessionAgentState,
	desc *protocol.AgentDescriptor,
	rawPrompt string,
	crewObjective string,
	isCrewCmd bool,
	readyIDs []string,
	readyStates []uibridge.AgentAttachmentState,
	usePendingComposer bool,
) bool {
	cr := as.ensureCrewLocked()
	if as.catalogLoaded && !cr.supportsCrew {
		as.errText = tr("Remote host does not support AI Crew in this session.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	if isCrewCmd && crewObjective == "" && len(readyIDs) == 0 {
		cr.modeEnabled = true
		if usePendingComposer {
			as.draft = ""
		}
		ck := as.ensureCockpitLocked()
		ck.slashMenuOpen = false
		ck.activeMenuIdx = 0
		as.composerFocusPending = true
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true
	}

	effPrompt := rawPrompt
	if isCrewCmd {
		effPrompt = crewObjective
	}

	activeCrew := resolveRunningCrewForPromptLocked(as, cr)
	if !isCrewCmd && cr.modeEnabled {
		if steerID := strings.TrimSpace(cr.steerDispatchID); steerID != "" {
			if activeCrew != nil && hasLiveCrewWorker(activeCrew.Workers, steerID) {
				return cs.routeAgentCrewWorkerSteerLocked(as, activeCrew.CrewID, steerID, effPrompt, usePendingComposer)
			}
			cr.steerDispatchID = ""
		}
	}

	if (effPrompt == "" && len(readyIDs) == 0) || as.activeRunID != "" ||
		as.selectedAgentID == "" || as.currentCwd == "" || (desc != nil && !agentDescriptorSelectable(*desc)) {
		as.mu.Unlock()
		return false
	}
	if !isCrewCmd && cr.modeEnabled && activeCrew != nil {
		return cs.routeAgentCrewFollowUpLocked(as, activeCrew.CrewID, effPrompt, readyIDs, readyStates, usePendingComposer)
	}

	runID := protocol.NewID()
	agentID, agentName := as.currentAgentIdentityLocked()
	cwd := as.currentCwd
	convID := as.conversationID
	mode := as.selectedMode
	model := as.currentSelectedModelLocked()
	effort := as.currentSelectedEffortLocked()
	policy := as.ensureCockpitLocked().approvalPolicy
	allowed := append([]string(nil), cr.allowedAgents...)
	maxPar := clampCrewMaxParallel(cr.maxParallel)
	sendFn := as.sendFn
	as.mu.Unlock()

	msg := protocol.AgentMessage{
		Type:            protocol.AgentMsgCrewStart,
		RequestID:       protocol.NewID(),
		RunID:           runID,
		TaskID:          runID,
		AgentID:         agentID,
		Cwd:             cwd,
		Prompt:          effPrompt,
		ConversationID:  convID,
		AllowedAgents:   allowed,
		MaxParallel:     maxPar,
		Mode:            mode,
		Model:           model,
		ReasoningEffort: effort,
		ApprovalPolicy:  policy,
		AttachmentIDs:   readyIDs,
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
	savedDraft := as.draft
	savedPending := as.pendingAttachments
	if usePendingComposer {
		as.draft = ""
		as.pendingAttachments = nil
	}
	ck := as.ensureCockpitLocked()
	ck.slashMenuOpen = false
	ck.atMenuOpen = false
	ck.activeTaskID = runID
	cr = as.ensureCrewLocked()
	if isCrewCmd {
		cr.modeEnabled = true
	}
	cr.poolOpen = false
	cr.dockCollapsed = false
	cr.suppressAutoCrew = false
	cr.inspectingCrewID = ""
	cr.inspectingDispatchID = ""
	cr.steerDispatchID = ""
	as.modelPickerOpen = false
	as.modelQuery = ""
	as.effortPickerOpen = false
	as.activeWorktreePath = ""
	as.activeWorktreeBranch = ""
	as.errText = ""
	as.statusBanner = tr("Starting AI Crew…")
	as.historyLoadReqID = ""
	as.historyLoading = false
	startedAt := time.Now()
	as.activeRunID = runID
	as.rememberRunMetadataLocked(runID, runID, agentID, agentName, cwd, convID, effPrompt, readyStates, startedAt)
	if convID != "" {
		as.upsertRecentSessionFromActivityLocked(agentID, cwd, convID, effPrompt, startedAt.Unix())
	}
	as.msgSeq++
	as.messages = append(as.messages, &agentChatMessage{
		id:          fmt.Sprintf("u-%d", as.msgSeq),
		runID:       runID,
		role:        "user",
		text:        effPrompt,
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
		startedAt:     startedAt,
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
		as.rollbackFailedCrewStartLocked(runID, savedDraft, savedPending, usePendingComposer, sendErr)
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	cs.updateSessionUI(func() {})
	return true
}
