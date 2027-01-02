package main

import (
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) toggleAgentCrewMode() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if as.catalogLoaded && !cr.supportsCrew {
		as.mu.Unlock()
		return
	}
	cr.modeEnabled = !cr.modeEnabled
	if !cr.modeEnabled {
		cr.poolOpen = false
		cr.steerDispatchID = ""
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentCrewPool() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if as.catalogLoaded && !cr.supportsCrew {
		as.mu.Unlock()
		return
	}
	cr.poolOpen = !cr.poolOpen
	if cr.poolOpen {
		as.modelPickerOpen = false
		as.modelQuery = ""
		as.effortPickerOpen = false
		as.dirPickerOpen = false
		as.historyOpen = false
		ck := as.ensureCockpitLocked()
		ck.slashMenuOpen = false
		ck.atMenuOpen = false
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentCrewAllowedAgent(agentID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	target := strings.TrimSpace(agentID)
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if target == "" || strings.EqualFold(target, "auto") {
		cr.allowedAgents = nil
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	found := -1
	for i, existing := range cr.allowedAgents {
		if strings.EqualFold(existing, target) {
			found = i
			break
		}
	}
	if found >= 0 {
		cr.allowedAgents = append(cr.allowedAgents[:found], cr.allowedAgents[found+1:]...)
	} else if len(cr.allowedAgents) < protocol.AgentMaxCrewAllowedAgents {
		cr.allowedAgents = append(cr.allowedAgents, target)
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentCrewMaxParallel(n int) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCrewLocked().maxParallel = clampCrewMaxParallel(n)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentCrewDock() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	cr.dockCollapsed = !cr.dockCollapsed
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentCrewRun(crewID string) {
	as := cs.ensureAgentState()
	cid := strings.TrimSpace(crewID)
	if as == nil || cid == "" {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if findCrewIndexLocked(cr, cid) >= 0 {
		cr.activeCrewID = cid
		cr.suppressAutoCrew = false
		cr.dockCollapsed = false
		cr.inspectingCrewID = ""
		cr.inspectingDispatchID = ""
		cr.steerDispatchID = ""
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentCrewWorkerSteer(dispatchID string) {
	as := cs.ensureAgentState()
	did := strings.TrimSpace(dispatchID)
	if as == nil || did == "" {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if cr.steerDispatchID == did {
		cr.steerDispatchID = ""
	} else {
		cr.steerDispatchID = did
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentCrewWorkerSteerDraft(dispatchID, draft string) {
	as := cs.ensureAgentState()
	did := strings.TrimSpace(dispatchID)
	if as == nil || did == "" {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if cr.steerDrafts == nil {
		cr.steerDrafts = make(map[string]string)
	}
	cr.steerDrafts[did] = draft
	as.mu.Unlock()
}

func (cs *controllerSession) setAgentCrewGateDraft(gateID, draft string) {
	as := cs.ensureAgentState()
	gid := strings.TrimSpace(gateID)
	if as == nil || gid == "" {
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if cr.gateDrafts == nil {
		cr.gateDrafts = make(map[string]string)
	}
	cr.gateDrafts[gid] = draft
	as.mu.Unlock()
}

func (cs *controllerSession) resolveEffectiveCrewID(crewID string) string {
	as := cs.ensureAgentState()
	if as == nil {
		return strings.TrimSpace(crewID)
	}
	if cid := strings.TrimSpace(crewID); cid != "" {
		return cid
	}
	as.mu.Lock()
	defer as.mu.Unlock()
	cr := as.ensureCrewLocked()
	reconcileActiveCrewIDLocked(cr, as.currentCwd, as.conversationID)
	return strings.TrimSpace(cr.activeCrewID)
}

func (cs *controllerSession) triggerAgentCrewAction(crewID, action, dispatchID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if !protocol.IsValidAgentCrewAction(act) {
		return
	}
	cid := cs.resolveEffectiveCrewID(crewID)
	if cid == "" {
		return
	}

	var confirmKey string
	switch act {
	case protocol.AgentCrewActionApplyIntegration:
		confirmKey = uibridge.ConfirmKeyCrewApply(cid)
	case protocol.AgentCrewActionDiscard:
		confirmKey = uibridge.ConfirmKeyCrewDiscard(cid)
	case protocol.AgentCrewActionCancel:
		confirmKey = uibridge.ConfirmKeyCrewCancel(cid)
	}
	if confirmKey != "" && !cs.armOrConfirmAgentDestructive(confirmKey) {
		return
	}

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgCrewAction,
		RequestID:  protocol.NewID(),
		CrewID:     cid,
		CrewAction: act,
		DispatchID: strings.TrimSpace(dispatchID),
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) sendAgentCrewMessage(crewID, dispatchID, prompt string, interrupt bool) {
	as := cs.ensureAgentState()
	txt := strings.TrimSpace(prompt)
	if as == nil || txt == "" {
		return
	}
	cid := cs.resolveEffectiveCrewID(crewID)
	if cid == "" {
		return
	}
	did := strings.TrimSpace(dispatchID)
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgCrewSend,
		RequestID:  protocol.NewID(),
		CrewID:     cid,
		DispatchID: did,
		Prompt:     txt,
		Interrupt:  interrupt,
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if did != "" {
		delete(cr.steerDrafts, did)
		if cr.steerDispatchID == did {
			cr.steerDispatchID = ""
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) resolveAgentCrewGate(crewID, gateID, resolution string) {
	as := cs.ensureAgentState()
	gid := strings.TrimSpace(gateID)
	res := strings.TrimSpace(resolution)
	if as == nil || gid == "" || res == "" {
		return
	}
	cid := cs.resolveEffectiveCrewID(crewID)
	if cid == "" {
		return
	}
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgCrewGateResolve,
		RequestID: protocol.NewID(),
		CrewID:    cid,
		GateID:    gid,
		Message:   res,
		Prompt:    res,
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	delete(cr.gateDrafts, gid)
	if idx := findCrewIndexLocked(cr, cid); idx >= 0 {
		for gi := range cr.crews[idx].Gates {
			if cr.crews[idx].Gates[gi].GateID == gid {
				cr.crews[idx].Gates[gi].Status = protocol.AgentCrewGateStatusResolved
				cr.crews[idx].Gates[gi].Resolution = res
			}
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) inspectAgentCrewWorker(crewID, dispatchID string) {
	as := cs.ensureAgentState()
	did := strings.TrimSpace(dispatchID)
	if as == nil || did == "" {
		return
	}
	cid := cs.resolveEffectiveCrewID(crewID)
	var targetTaskID string
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	if idx := findCrewIndexLocked(cr, cid); idx >= 0 {
		for _, w := range cr.crews[idx].Workers {
			if w.DispatchID == did {
				cr.inspectingCrewID = cr.crews[idx].CrewID
				cr.inspectingDispatchID = w.DispatchID
				targetTaskID = nonEmptyString(strings.TrimSpace(w.BackgroundTaskID), strings.TrimSpace(w.TaskID))
				break
			}
		}
	}
	as.mu.Unlock()
	if targetTaskID != "" {
		cs.subscribeAgentTask(targetTaskID)
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) exitAgentCrewWorkerInspect() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	var coordTaskID string
	as.mu.Lock()
	cr := as.ensureCrewLocked()
	targetCrewID := nonEmptyString(cr.inspectingCrewID, cr.activeCrewID)
	if idx := findCrewIndexLocked(cr, targetCrewID); idx >= 0 {
		coordTaskID = strings.TrimSpace(cr.crews[idx].CoordinatorTaskID)
	}
	cr.inspectingCrewID = ""
	cr.inspectingDispatchID = ""
	as.mu.Unlock()
	if coordTaskID != "" {
		cs.subscribeAgentTask(coordTaskID)
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) previewAgentCrewDiff(targetPath string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	path := strings.TrimSpace(targetPath)
	if path == "" {
		cr := as.ensureCrewLocked()
		if idx := findCrewIndexLocked(cr, cr.activeCrewID); idx >= 0 {
			path = nonEmptyString(strings.TrimSpace(cr.crews[idx].IntegrationPath), strings.TrimSpace(cr.crews[idx].Cwd))
		}
	}
	if path == "" {
		path = as.effectiveTargetCwdLocked()
	}
	ck := as.ensureCockpitLocked()
	ck.diffOpen = true
	if path == "" {
		ck.diffLoading = false
		ck.diffErr = tr("Select an allowed workspace directory first.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	ck.diffLoading = true
	ck.diffErr = ""
	ck.diffReqID = reqID
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitDiff,
		RequestID: reqID,
		Cwd:       path,
	}); err != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		ck.diffLoading = false
		ck.diffErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}
