package main

import (
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

type crewApprovalResolution struct {
	decision string
	optionID string
}

type agentCrewState struct {
	supportsCrew         bool
	modeEnabled          bool
	allowedAgents        []string
	maxParallel          int
	poolOpen             bool
	dockCollapsed        bool
	activeCrewID         string
	suppressAutoCrew     bool
	crews                []protocol.AgentCrewRunSummary
	inspectingCrewID     string
	inspectingDispatchID string
	steerDispatchID      string
	steerDrafts          map[string]string
	gateDrafts           map[string]string
	workerQuestions      map[string]*uibridge.AgentQuestionState
	resolvedApprovals    map[string]crewApprovalResolution
}

func newAgentCrewState() *agentCrewState {
	return &agentCrewState{
		maxParallel:       uibridge.DefaultCrewMaxParallel,
		steerDrafts:       make(map[string]string),
		gateDrafts:        make(map[string]string),
		workerQuestions:   make(map[string]*uibridge.AgentQuestionState),
		resolvedApprovals: make(map[string]crewApprovalResolution),
	}
}

func (as *sessionAgentState) ensureCrewLocked() *agentCrewState {
	if as.crew == nil {
		as.crew = newAgentCrewState()
	}
	if as.crew.maxParallel <= 0 {
		as.crew.maxParallel = uibridge.DefaultCrewMaxParallel
	}
	return as.crew
}

func clampCrewMaxParallel(n int) int {
	if n <= 0 {
		return uibridge.DefaultCrewMaxParallel
	}
	if n > protocol.AgentMaxCrewParallel {
		return protocol.AgentMaxCrewParallel
	}
	return n
}

func (cs *controllerSession) handleAgentCrewCatalogLocked(cat *protocol.AgentCatalog) {
	if cs == nil || cs.agent == nil || cat == nil {
		return
	}
	as := cs.agent
	cr := as.ensureCrewLocked()
	cr.supportsCrew = cat.SupportsCrew
	if !cat.SupportsCrew {
		cr.modeEnabled = false
		cr.poolOpen = false
	}
	if len(cr.allowedAgents) > 0 && len(as.agents) > 0 {
		filtered := make([]string, 0, len(cr.allowedAgents))
		for _, id := range cr.allowedAgents {
			if desc := findSelectableAgentDescriptor(as.agents, id); desc != nil {
				filtered = append(filtered, desc.ID)
			}
		}
		cr.allowedAgents = filtered
	}
	if len(cat.ActiveCrews) > 0 {
		for _, incoming := range cat.ActiveCrews {
			upsertCrewSummaryLocked(cr, incoming)
		}
		reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
		sanitizeCrewTargetsLocked(cr)
		syncCrewInteractiveCachesLocked(cr)
		if cr.activeCrewID != "" {
			cr.dockCollapsed = false
		}
	}
}

func (cs *controllerSession) handleAgentCrewMessage(msg protocol.AgentMessage) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	switch msg.Type {
	case protocol.AgentMsgCrewSnapshot:
		if msg.Crew == nil || strings.TrimSpace(msg.Crew.CrewID) == "" {
			return true
		}
		var refreshDiff bool
		as.mu.Lock()
		cr := as.ensureCrewLocked()
		incoming := *msg.Crew
		incomingID := strings.TrimSpace(incoming.CrewID)
		prevActiveID := cr.activeCrewID
		isNew := findCrewIndexLocked(cr, incomingID) < 0
		upsertCrewSummaryLocked(cr, incoming)

		ck := as.ensureCockpitLocked()
		coordTID := strings.TrimSpace(incoming.CoordinatorTaskID)
		matchesActiveRun := as.activeRunID != "" && coordTID != "" &&
			(as.activeRunID == coordTID || ck.activeTaskID == coordTID)
		contextMatch := crewMatchesContext(incoming, as.currentCwd, as.conversationID)

		shouldAdopt := false
		switch {
		case prevActiveID == incomingID && (contextMatch || cr.inspectingCrewID == incomingID):
			shouldAdopt = true
		case matchesActiveRun:
			shouldAdopt = true
		case !contextMatch:
			shouldAdopt = false
		case cr.suppressAutoCrew && strings.TrimSpace(as.conversationID) == "":
			shouldAdopt = isNew
		default:
			if prevActiveID == "" {
				shouldAdopt = true
			} else if prevIdx := findCrewIndexLocked(cr, prevActiveID); prevIdx < 0 ||
				uibridge.IsCrewTerminalStatus(cr.crews[prevIdx].Status) ||
				!crewMatchesContext(cr.crews[prevIdx], as.currentCwd, as.conversationID) {
				shouldAdopt = true
			}
		}

		if shouldAdopt {
			cr.activeCrewID = incomingID
			cr.suppressAutoCrew = false
			if isNew {
				cr.dockCollapsed = false
			}
			if as.conversationID == "" && strings.TrimSpace(incoming.ConversationID) != "" && cr.inspectingDispatchID == "" {
				as.conversationID = strings.TrimSpace(incoming.ConversationID)
			}
			if coordTID != "" && cr.inspectingDispatchID == "" &&
				(ck.activeTaskID == "" || ck.activeTaskID == as.activeRunID) {
				ck.activeTaskID = coordTID
			}
			if as.statusBanner == tr("Starting AI Crew…") {
				as.statusBanner = ""
			}
			stLower := strings.ToLower(strings.TrimSpace(incoming.Status))
			brainParkedOrDone := uibridge.IsCrewTerminalStatus(stLower) ||
				stLower == protocol.AgentCrewStatusWaitingWorkers ||
				stLower == protocol.AgentCrewStatusNeedsYou ||
				stLower == protocol.AgentCrewStatusReadyToApply
			if brainParkedOrDone && as.activeRunID != "" && cr.inspectingDispatchID == "" {
				belongsToCoord := (coordTID != "" && (as.activeRunID == coordTID || ck.activeTaskID == coordTID)) ||
					as.activeRunID == incomingID ||
					(coordTID == "" && (cr.modeEnabled || prevActiveID == incomingID))
				if belongsToCoord {
					activeRun := as.activeRunID
					isCancelled := stLower == protocol.AgentCrewStatusCancelled
					isFailed := stLower == protocol.AgentCrewStatusFailed
					if m := as.findMessageByRunLocked(activeRun); m != nil {
						m.streaming = false
						m.activePhase = ""
						if isCancelled {
							m.cancelled = true
							m.statusText = tr("Cancelled")
						} else {
							m.statusText = ""
						}
						if isFailed && strings.TrimSpace(incoming.Error) != "" && m.errorText == "" {
							m.errorText = strings.TrimSpace(incoming.Error)
						}
						finalToolStatus := "success"
						if isCancelled || isFailed {
							finalToolStatus = "error"
						}
						settleRunningToolsLocked(m, finalToolStatus)
					}
					as.markBackgroundRunFinishedLocked(activeRun)
					as.activeRunID = ""
					as.stopElapsedTickerLocked()
				}
			}
		} else {
			reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
		}
		sanitizeCrewTargetsLocked(cr)
		syncCrewInteractiveCachesLocked(cr)
		if incoming.Status == protocol.AgentCrewStatusApplied &&
			cr.activeCrewID == incomingID &&
			(ck.diffOpen || uibridge.IsOverviewSectionExpanded(as.overviewExpanded, uibridge.OverviewSectionReview)) {
			refreshDiff = true
		}
		as.mu.Unlock()
		if refreshDiff {
			cs.requestAgentDiff()
		}
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgCrewListResult:
		as.mu.Lock()
		cr := as.ensureCrewLocked()
		cr.crews = make([]protocol.AgentCrewRunSummary, 0, len(msg.Crews))
		for _, c := range msg.Crews {
			if strings.TrimSpace(c.CrewID) != "" {
				cr.crews = append(cr.crews, cloneProtocolCrewSummary(c))
			}
		}
		reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
		sanitizeCrewTargetsLocked(cr)
		syncCrewInteractiveCachesLocked(cr)
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true
	}
	return false
}

func findCrewIndexLocked(cr *agentCrewState, crewID string) int {
	want := strings.TrimSpace(crewID)
	if cr == nil || want == "" {
		return -1
	}
	for i := range cr.crews {
		if strings.TrimSpace(cr.crews[i].CrewID) == want {
			return i
		}
	}
	return -1
}

func cloneProtocolCrewSummary(src protocol.AgentCrewRunSummary) protocol.AgentCrewRunSummary {
	cp := src
	cp.AllowedAgents = append([]string(nil), src.AllowedAgents...)
	cp.ConflictFiles = append([]string(nil), src.ConflictFiles...)
	if len(src.Tasks) > 0 {
		cp.Tasks = make([]protocol.AgentCrewTask, len(src.Tasks))
		for i, t := range src.Tasks {
			tc := t
			tc.Deps = append([]string(nil), t.Deps...)
			cp.Tasks[i] = tc
		}
	}
	if len(src.Workers) > 0 {
		cp.Workers = append([]protocol.AgentCrewWorker(nil), src.Workers...)
	}
	if len(src.Gates) > 0 {
		cp.Gates = make([]protocol.AgentCrewGate, len(src.Gates))
		for i, g := range src.Gates {
			gc := g
			gc.Options = append([]string(nil), g.Options...)
			cp.Gates[i] = gc
		}
	}
	return cp
}

func upsertCrewSummaryLocked(cr *agentCrewState, incoming protocol.AgentCrewRunSummary) {
	if cr == nil || strings.TrimSpace(incoming.CrewID) == "" {
		return
	}
	cp := cloneProtocolCrewSummary(incoming)
	if idx := findCrewIndexLocked(cr, cp.CrewID); idx >= 0 {
		cr.crews[idx] = cp
		return
	}
	cr.crews = append(cr.crews, cp)
}

func reconcileActiveCrewIDLocked(cr *agentCrewState, currentCwd, conversationID string) {
	if cr == nil || len(cr.crews) == 0 {
		if cr != nil {
			cr.activeCrewID = ""
		}
		return
	}
	if cr.inspectingCrewID != "" && findCrewIndexLocked(cr, cr.inspectingCrewID) >= 0 {
		cr.activeCrewID = cr.inspectingCrewID
		return
	}
	if idx := findCrewIndexLocked(cr, cr.activeCrewID); idx >= 0 {
		if crewMatchesContext(cr.crews[idx], currentCwd, conversationID) {
			return
		}
	}
	cr.activeCrewID = ""
	if cr.suppressAutoCrew && strings.TrimSpace(conversationID) == "" {
		return
	}
	cr.activeCrewID = pickCrewIDForContextLocked(cr, currentCwd, conversationID)
}

func syncCrewInteractiveCachesLocked(cr *agentCrewState) {
	if cr == nil {
		return
	}
	if cr.workerQuestions == nil {
		cr.workerQuestions = make(map[string]*uibridge.AgentQuestionState)
	}
	if cr.resolvedApprovals == nil {
		cr.resolvedApprovals = make(map[string]crewApprovalResolution)
	}
	seenQ := make(map[string]bool)
	seenA := make(map[string]bool)
	for _, c := range cr.crews {
		for _, w := range c.Workers {
			taskID := nonEmptyString(strings.TrimSpace(w.BackgroundTaskID), strings.TrimSpace(w.TaskID))
			if w.PendingApproval != nil && strings.TrimSpace(w.PendingApproval.ID) != "" {
				seenA[strings.TrimSpace(w.PendingApproval.ID)] = true
			}
			if w.PendingQuestion == nil || strings.TrimSpace(w.PendingQuestion.ID) == "" {
				continue
			}
			qid := strings.TrimSpace(w.PendingQuestion.ID)
			seenQ[qid] = true
			fresh := questionStateFromProtocol(taskID, "", w.PendingQuestion)
			if prev, ok := cr.workerQuestions[qid]; ok && prev != nil {
				if fresh.Status == "" && prev.Status != "" {
					fresh.Status = prev.Status
					fresh.Answers = append([]uibridge.AgentQuestionAnswerState(nil), prev.Answers...)
				} else if fresh.Status == "" {
					byID := make(map[string]uibridge.AgentQuestionItemState, len(prev.Questions))
					for _, item := range prev.Questions {
						byID[item.ID] = item
					}
					for i := range fresh.Questions {
						if oldItem, exists := byID[fresh.Questions[i].ID]; exists {
							fresh.Questions[i].SelectedIDs = append([]string(nil), oldItem.SelectedIDs...)
							fresh.Questions[i].OtherText = oldItem.OtherText
						}
					}
				}
			}
			cr.workerQuestions[qid] = fresh
		}
	}
	for qid := range cr.workerQuestions {
		if !seenQ[qid] {
			delete(cr.workerQuestions, qid)
		}
	}
	for aid := range cr.resolvedApprovals {
		if !seenA[aid] {
			delete(cr.resolvedApprovals, aid)
		}
	}
}

func (as *sessionAgentState) findCrewWorkerPendingQuestionLocked(questionID string) *uibridge.AgentQuestionState {
	if as == nil || as.crew == nil || strings.TrimSpace(questionID) == "" {
		return nil
	}
	q := as.crew.workerQuestions[strings.TrimSpace(questionID)]
	if q != nil && strings.TrimSpace(q.Status) == "" {
		return q
	}
	return nil
}

func (as *sessionAgentState) resolveCrewWorkerApprovalLocked(approvalID, decision, optionID string) {
	if as == nil || strings.TrimSpace(approvalID) == "" {
		return
	}
	cr := as.ensureCrewLocked()
	if cr.resolvedApprovals == nil {
		cr.resolvedApprovals = make(map[string]crewApprovalResolution)
	}
	cr.resolvedApprovals[strings.TrimSpace(approvalID)] = crewApprovalResolution{
		decision: strings.TrimSpace(decision),
		optionID: strings.TrimSpace(optionID),
	}
}
