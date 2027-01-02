package main

import (
	"log"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

const maxAgentAutoReconnectAttempts = 3

// agentReconnectBackoffForAttempt returns the short exponential backoff (1s, 2s, 4s)
// for automatic Agent Mode reconnect attempts 1..3. Tests may override via
// agentReconnectDelayHook and agentReconnectStartTabHook.
var (
	agentReconnectDelayHook    func(attempt int) time.Duration
	agentReconnectStartTabHook func(a *app, params sessionStartParams)
)

func agentReconnectBackoffForAttempt(attempt int) time.Duration {
	if agentReconnectDelayHook != nil {
		return agentReconnectDelayHook(attempt)
	}
	switch attempt {
	case 1:
		return 1 * time.Second
	case 2:
		return 2 * time.Second
	default:
		return 4 * time.Second
	}
}

// agentReconnectState carries full sessionAgentState across automatic or manual
// reconnectSessionTab replacements so chat messages, active task subscriptions,
// background runs, drafts, PTY screen buffer, and crew preferences survive drops.
type agentReconnectState struct {
	wasEverConnected      bool
	selectedAgentID       string
	selectedMode          string
	selectedModelByAgent  map[string]string
	selectedEffortByAgent map[string]string
	currentCwd            string
	conversationID        string
	viewMode              int
	draft                 string
	messages              []*agentChatMessage
	msgSeq                int
	activeRunID           string
	externalInProgress    bool
	activeWorktreePath    string
	activeWorktreeBranch  string
	activeTaskID          string
	taskSeqs              map[string]int64
	tasks                 []protocol.AgentTaskSummary
	approvalPolicy        string
	approvalPolicyUserSet bool
	useWorktree           bool
	queuedPrompts         []agentQueuedPrompt
	backgroundRuns        map[string]*agentDetachedRun
	backgroundOrder       []string
	unreadDoneConvs       map[string]bool
	recentSessions        []protocol.AgentHistoryItem
	agents                []protocol.AgentDescriptor
	allowedRoots          []string
	discoveredWorkspaces  []protocol.AgentDiscoveredWorkspace
	canManageRoots        bool
	sidebarOpen           bool
	sidebarWidth          float32
	sidebarHideEmpty      bool
	sidebarPrefsLoaded    bool
	archiveFilter         string
	overviewOpen          bool
	overviewExpanded      map[string]bool
	sidebarCollapsed      map[string]bool
	sidebarShowAll        map[string]bool
	historyOrigin         string
	ptyScreen             *terminal.Screen
	ptyDesiredCols        int
	ptyDesiredRows        int
	ptyDraft              string
	crewSupports          bool
	crewModeEnabled       bool
	crewAllowedAgents     []string
	crewMaxParallel       int
	crewDockCollapsed     bool
	crewActiveID          string
	crewSuppressAuto      bool
	crews                 []protocol.AgentCrewRunSummary
}

func cloneStringMap[V any](src map[string]V) map[string]V {
	if len(src) == 0 {
		return make(map[string]V)
	}
	out := make(map[string]V, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneAgentChatMessageForReconnect(src *agentChatMessage) *agentChatMessage {
	if src == nil {
		return nil
	}
	cp := *src
	cp.attachments = append([]uibridge.AgentAttachmentState(nil), src.attachments...)
	cp.blocks = append([]agentMessageBlock(nil), src.blocks...)
	cp.blockExpanded = cloneStringMap(src.blockExpanded)
	cp.approvalsExpanded = cloneStringMap(src.approvalsExpanded)
	cp.artifacts = append([]uibridge.AgentArtifactState(nil), src.artifacts...)
	if len(src.tools) > 0 {
		cp.tools = make([]*agentChatTool, 0, len(src.tools))
		for _, tc := range src.tools {
			if tc == nil {
				continue
			}
			tCopy := *tc
			cp.tools = append(cp.tools, &tCopy)
		}
	}
	cp.approval = cloneApprovalState(src.approval)
	if len(src.approvals) > 0 {
		cp.approvals = make([]*uibridge.AgentApprovalState, 0, len(src.approvals))
		for _, ap := range src.approvals {
			cp.approvals = append(cp.approvals, cloneApprovalState(ap))
		}
	}
	if len(src.questions) > 0 {
		cp.questions = make([]*uibridge.AgentQuestionState, 0, len(src.questions))
		for _, q := range src.questions {
			cp.questions = append(cp.questions, cloneQuestionState(q))
		}
	}
	if src.escalateHint != nil {
		hCopy := *src.escalateHint
		cp.escalateHint = &hCopy
	}
	return &cp
}

func (cs *controllerSession) captureAgentReconnectState() *agentReconnectState {
	if cs == nil || !cs.isAgentMode() || cs.agent == nil {
		return nil
	}
	as := cs.agent
	as.mu.Lock()
	defer as.mu.Unlock()

	ck := as.ensureCockpitLocked()
	up := ck.ensureUpgradeLocked()
	cr := as.ensureCrewLocked()

	msgs := make([]*agentChatMessage, 0, len(as.messages))
	for _, m := range as.messages {
		if cloned := cloneAgentChatMessageForReconnect(m); cloned != nil {
			msgs = append(msgs, cloned)
		}
	}
	bgRuns := make(map[string]*agentDetachedRun, len(as.backgroundRuns))
	for k, v := range as.backgroundRuns {
		if v == nil {
			continue
		}
		cp := *v
		cp.attachments = append([]uibridge.AgentAttachmentState(nil), v.attachments...)
		bgRuns[k] = &cp
	}
	crewsCopy := make([]protocol.AgentCrewRunSummary, 0, len(cr.crews))
	for _, item := range cr.crews {
		crewsCopy = append(crewsCopy, cloneProtocolCrewSummary(item))
	}
	queuedCopy := make([]agentQueuedPrompt, 0, len(up.queue))
	for _, q := range up.queue {
		queuedCopy = append(queuedCopy, agentQueuedPrompt{
			text:        q.text,
			attachments: append([]uibridge.AgentAttachmentState(nil), q.attachments...),
		})
	}

	return &agentReconnectState{
		wasEverConnected:      as.everConnected.Load() || cs.mediaConnected.Load() || as.catalogLoaded,
		selectedAgentID:       as.selectedAgentID,
		selectedMode:          as.selectedMode,
		selectedModelByAgent:  cloneStringMap(as.selectedModelByAgent),
		selectedEffortByAgent: cloneStringMap(as.selectedEffortByAgent),
		currentCwd:            as.currentCwd,
		conversationID:        as.conversationID,
		viewMode:              as.viewMode,
		draft:                 as.draft,
		messages:              msgs,
		msgSeq:                as.msgSeq,
		activeRunID:           as.activeRunID,
		externalInProgress:    as.externalInProgress,
		activeWorktreePath:    as.activeWorktreePath,
		activeWorktreeBranch:  as.activeWorktreeBranch,
		activeTaskID:          ck.activeTaskID,
		taskSeqs:              cloneStringMap(ck.taskSeqs),
		tasks:                 append([]protocol.AgentTaskSummary(nil), ck.tasks...),
		approvalPolicy:        ck.approvalPolicy,
		approvalPolicyUserSet: ck.approvalPolicyUserSet,
		useWorktree:           up.useWorktree,
		queuedPrompts:         queuedCopy,
		backgroundRuns:        bgRuns,
		backgroundOrder:       append([]string(nil), as.backgroundOrder...),
		unreadDoneConvs:       cloneStringMap(as.unreadDoneConvs),
		recentSessions:        append([]protocol.AgentHistoryItem(nil), as.recentSessions...),
		agents:                append([]protocol.AgentDescriptor(nil), as.agents...),
		allowedRoots:          append([]string(nil), as.allowedRoots...),
		discoveredWorkspaces:  append([]protocol.AgentDiscoveredWorkspace(nil), as.discoveredWorkspaces...),
		canManageRoots:        as.canManageRoots,
		sidebarOpen:           as.sidebarOpen,
		sidebarWidth:          as.sidebarWidth,
		sidebarHideEmpty:      as.sidebarHideEmpty,
		sidebarPrefsLoaded:    as.sidebarPrefsLoaded,
		archiveFilter:         as.archiveFilter,
		overviewOpen:          as.overviewOpen,
		overviewExpanded:      cloneStringMap(as.overviewExpanded),
		sidebarCollapsed:      cloneStringMap(as.sidebarCollapsed),
		sidebarShowAll:        cloneStringMap(as.sidebarShowAll),
		historyOrigin:         as.historyOrigin,
		ptyScreen:             as.ptyScreen,
		ptyDesiredCols:        as.ptyDesiredCols,
		ptyDesiredRows:        as.ptyDesiredRows,
		ptyDraft:              as.ptyDraft,
		crewSupports:          cr.supportsCrew,
		crewModeEnabled:       cr.modeEnabled,
		crewAllowedAgents:     append([]string(nil), cr.allowedAgents...),
		crewMaxParallel:       cr.maxParallel,
		crewDockCollapsed:     cr.dockCollapsed,
		crewActiveID:          cr.activeCrewID,
		crewSuppressAuto:      cr.suppressAutoCrew,
		crews:                 crewsCopy,
	}
}

func (cs *controllerSession) applyAgentReconnectFromParams(params sessionStartParams) {
	if cs == nil || cs.agent == nil {
		return
	}
	as := cs.agent
	if params.agentReconnectAttempt > 0 {
		as.mu.Lock()
		as.reconnectAttempt = params.agentReconnectAttempt
		as.mu.Unlock()
	}
	snap := params.agentReconnect
	if snap == nil {
		return
	}
	as.active.Store(true)
	if snap.wasEverConnected {
		as.everConnected.Store(true)
	}
	if len(snap.agents) > 0 || len(snap.messages) > 0 || snap.viewMode == 1 {
		as.ready.Store(true)
	}

	as.mu.Lock()
	as.pendingReconnectResume = true
	as.selectedAgentID = snap.selectedAgentID
	as.selectedMode = snap.selectedMode
	as.selectedModelByAgent = cloneStringMap(snap.selectedModelByAgent)
	as.selectedEffortByAgent = cloneStringMap(snap.selectedEffortByAgent)
	as.currentCwd = snap.currentCwd
	as.browseDir = snap.currentCwd
	as.conversationID = snap.conversationID
	as.viewMode = snap.viewMode
	as.draft = snap.draft
	as.messages = snap.messages
	as.msgSeq = snap.msgSeq
	as.activeRunID = snap.activeRunID
	as.externalInProgress = snap.externalInProgress
	as.activeWorktreePath = snap.activeWorktreePath
	as.activeWorktreeBranch = snap.activeWorktreeBranch
	as.backgroundRuns = snap.backgroundRuns
	as.backgroundOrder = append([]string(nil), snap.backgroundOrder...)
	as.unreadDoneConvs = cloneStringMap(snap.unreadDoneConvs)
	as.recentSessions = append([]protocol.AgentHistoryItem(nil), snap.recentSessions...)
	as.agents = append([]protocol.AgentDescriptor(nil), snap.agents...)
	as.allowedRoots = append([]string(nil), snap.allowedRoots...)
	as.discoveredWorkspaces = append([]protocol.AgentDiscoveredWorkspace(nil), snap.discoveredWorkspaces...)
	as.canManageRoots = snap.canManageRoots
	as.sidebarOpen = snap.sidebarOpen
	as.sidebarWidth = snap.sidebarWidth
	as.sidebarHideEmpty = snap.sidebarHideEmpty
	as.sidebarPrefsLoaded = snap.sidebarPrefsLoaded
	if snap.archiveFilter != "" {
		as.archiveFilter = snap.archiveFilter
	}
	as.overviewOpen = snap.overviewOpen
	as.overviewExpanded = cloneStringMap(snap.overviewExpanded)
	as.sidebarCollapsed = cloneStringMap(snap.sidebarCollapsed)
	as.sidebarShowAll = cloneStringMap(snap.sidebarShowAll)
	as.historyOrigin = snap.historyOrigin
	if snap.ptyScreen != nil {
		as.ptyScreen = snap.ptyScreen
	}
	as.ptyDesiredCols = snap.ptyDesiredCols
	as.ptyDesiredRows = snap.ptyDesiredRows
	as.ptyDraft = snap.ptyDraft

	ck := as.ensureCockpitLocked()
	ck.activeTaskID = snap.activeTaskID
	ck.taskSeqs = cloneStringMap(snap.taskSeqs)
	ck.tasks = append([]protocol.AgentTaskSummary(nil), snap.tasks...)
	if snap.approvalPolicy != "" {
		ck.approvalPolicy = snap.approvalPolicy
	}
	ck.approvalPolicyUserSet = snap.approvalPolicyUserSet
	up := ck.ensureUpgradeLocked()
	up.useWorktree = snap.useWorktree
	up.queue = append([]agentQueuedPrompt(nil), snap.queuedPrompts...)

	cr := as.ensureCrewLocked()
	cr.supportsCrew = snap.crewSupports
	cr.modeEnabled = snap.crewModeEnabled
	cr.allowedAgents = append([]string(nil), snap.crewAllowedAgents...)
	if snap.crewMaxParallel > 0 {
		cr.maxParallel = snap.crewMaxParallel
	}
	cr.dockCollapsed = snap.crewDockCollapsed
	cr.activeCrewID = snap.crewActiveID
	cr.suppressAutoCrew = snap.crewSuppressAuto
	cr.crews = append([]protocol.AgentCrewRunSummary(nil), snap.crews...)

	as.statusBanner = tr("Reconnecting to remote host — background task continues running…")
	if as.activeRunID != "" || as.hasStreamingHistoryLocked() {
		cs.startAgentElapsedTickerLocked(as)
	}
	as.mu.Unlock()
}

func (cs *controllerSession) markUserClosing() {
	if cs == nil {
		return
	}
	if cs.agent != nil {
		cs.agent.userClosing.Store(true)
		cs.agent.mu.Lock()
		if cs.agent.reconnectTimer != nil {
			cs.agent.reconnectTimer.Stop()
			cs.agent.reconnectTimer = nil
		}
		cs.agent.mu.Unlock()
	}
}

func (cs *controllerSession) markAgentReconnecting() {
	if cs != nil && cs.agent != nil {
		cs.agent.reconnectingReplace.Store(true)
	}
}

func (cs *controllerSession) endActiveSessionWithNoticeOpts(errMsg, appStatus, csStatus string, allowAutoReconnect bool) {
	if cs == nil || cs.app == nil || cs.closed.Load() {
		return
	}
	if !allowAutoReconnect {
		cs.markUserClosing()
	} else if cs.tryScheduleAgentAutoReconnect(csStatus) {
		return
	}
	cs.app.update(func() {
		if cs.app.hasSession(cs) && !cs.closed.Load() {
			cs.app.markSessionTabEnded(cs, errMsg, appStatus, csStatus, false)
		}
	})
}

func (cs *controllerSession) onAgentPeerConnected() {
	if cs == nil || !cs.isAgentMode() || cs.agent == nil {
		return
	}
	cs.agent.everConnected.Store(true)
}

// tryScheduleAgentAutoReconnect schedules silent Agent Mode reconnect (1st retry
// P2P if session was P2P, retries 2..3 forceTURN=true, 1s/2s/4s backoff) when an
// already-connected Agent Mode session drops unexpectedly.
func (cs *controllerSession) tryScheduleAgentAutoReconnect(reason string) bool {
	if cs == nil || cs.app == nil || !cs.isAgentMode() || cs.agent == nil {
		return false
	}
	as := cs.agent
	if as.userClosing.Load() || cs.closed.Load() || cs.app.quitting.Load() {
		return false
	}
	as.mu.Lock()
	eligible := as.everConnected.Load() || as.catalogLoaded || as.reconnectAttempt > 0
	if !eligible || as.reconnectAttempt >= maxAgentAutoReconnectAttempts {
		as.mu.Unlock()
		return false
	}
	if !as.reconnectScheduled.CompareAndSwap(false, true) {
		as.mu.Unlock()
		return true
	}
	nextAttempt := as.reconnectAttempt + 1
	as.reconnectAttempt = nextAttempt
	forceTURN := cs.forceRelay
	if nextAttempt >= 2 {
		forceTURN = true
	}
	delay := agentReconnectBackoffForAttempt(nextAttempt)
	as.statusBanner = tr("Reconnecting to remote host — background task continues running…")
	as.errText = ""
	if as.reconnectTimer != nil {
		as.reconnectTimer.Stop()
	}
	log.Printf("session %s agent auto-reconnect attempt %d/%d in %s (force_turn=%v, reason=%s)",
		cs.id, nextAttempt, maxAgentAutoReconnectAttempts, delay, forceTURN, reason)
	fire := func() {
		if as.userClosing.Load() || cs.app.quitting.Load() {
			return
		}
		cs.app.update(func() {
			if as.userClosing.Load() || cs.app.quitting.Load() || !cs.app.hasSession(cs) {
				return
			}
			cs.app.reconnectAgentSessionTabAttempt(cs, forceTURN, nextAttempt)
		})
	}
	if delay <= 0 {
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		fire()
		return true
	}
	as.reconnectTimer = time.AfterFunc(delay, fire)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	return true
}

func (a *app) reconnectAgentSessionTabAttempt(cs *controllerSession, forceTURN bool, attempt int) {
	if a == nil || cs == nil {
		return
	}
	agentSnap := cs.captureAgentReconnectState()
	cs.markAgentReconnecting()
	replaceID := cs.id
	targetID := cs.targetID
	pin := cs.getUnattendedPIN()
	if pin == "" {
		cs.mu.Lock()
		pin = cs.reconnectPIN
		cs.mu.Unlock()
	}
	guestMode := cs.guestMode
	targetDev := client.Device{
		ID:        cs.targetID,
		Name:      cs.targetName,
		Platform:  cs.targetPlatform,
		PublicKey: cs.targetPublicKey,
		Online:    true,
	}
	if !guestMode {
		if dev, ok := a.selectedDeviceByID(targetID); ok {
			targetDev = dev
			targetDev.Online = true
		}
	}
	guestLocalID := cs.getLocalID()
	guestAPI := cs.guestClient
	viewOnly := cs.localViewOnly.Load()
	prevLockOnDisconnect := cs.lockOnDisconnect.Load()

	params := sessionStartParams{
		attempt:                 1,
		targetID:                targetID,
		targetOverride:          &targetDev,
		pinOverride:             pin,
		unattended:              pin != "",
		sessionKind:             protocol.SessionKindAgent,
		replaceTabID:            replaceID,
		forceRelayState:         forceTURN,
		viewOnly:                viewOnly,
		initialLockOnDisconnect: &prevLockOnDisconnect,
		initialStatus:           tr("Reconnecting to remote host — background task continues running…"),
		agentReconnect:          agentSnap,
		agentReconnectAttempt:   attempt,
	}
	if guestMode {
		params.forceGuestMode = true
		params.guestLocalID = guestLocalID
		params.guestClient = guestAPI
	}
	if agentReconnectStartTabHook != nil {
		agentReconnectStartTabHook(a, params)
		return
	}
	a.startSessionInTab(params)
	if !a.quitting.Load() && a.hasSession(cs) && !cs.closed.Load() {
		if cs.agent != nil {
			cs.agent.reconnectingReplace.Store(false)
			cs.agent.reconnectScheduled.Store(false)
		}
		if cs.agent != nil && !cs.agent.userClosing.Load() {
			if cs.tryScheduleAgentAutoReconnect("reconnect start deferred") {
				return
			}
		}
		reason := strings.TrimSpace(a.err)
		if reason == "" {
			reason = tr("Connection lost")
		}
		a.markSessionTabEnded(cs, reason, tr("Connection lost"), reason, !cs.forceRelay)
	}
}

// reconcileAgentCatalogPostLoad handles post-catalog auto-reattach after a
// silent reconnect AND per-device last-session auto-resume on fresh connections.
func (cs *controllerSession) reconcileAgentCatalogPostLoad(
	cat *protocol.AgentCatalog,
	wasReconnect bool,
	wasCatalogLoaded bool,
	prevActiveRunID string,
	prevActiveTaskID string,
) {
	if cs == nil || cs.agent == nil || cat == nil {
		return
	}
	as := cs.agent

	if wasReconnect {
		cs.reconcileReconnectedAgentCatalog(as, cat, prevActiveRunID, prevActiveTaskID)
		return
	}
	if !wasCatalogLoaded {
		cs.autoResumeFreshAgentSessionFromPrefs(as, cat)
	}
}

func isNonWorkerAgentTask(t protocol.AgentTaskSummary) bool {
	return strings.TrimSpace(t.DispatchID) == "" &&
		!strings.EqualFold(strings.TrimSpace(t.CrewRole), "worker")
}

func (cs *controllerSession) reconcileReconnectedAgentCatalog(
	as *sessionAgentState,
	cat *protocol.AgentCatalog,
	prevActiveRunID string,
	prevActiveTaskID string,
) {
	var subscribeTaskID string
	var subscribeSinceSeq int64
	var loadHistoryReq *protocol.AgentMessage
	var nextQueued *agentQueuedPrompt

	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	curConvID := strings.TrimSpace(as.conversationID)
	wantTaskID := nonEmptyString(strings.TrimSpace(ck.activeTaskID), strings.TrimSpace(prevActiveTaskID))
	wantRunID := nonEmptyString(strings.TrimSpace(as.activeRunID), strings.TrimSpace(prevActiveRunID))

	// Check background runs that completed while disconnected -> mark unread_done.
	activeSet := make(map[string]bool, len(cat.ActiveTasks))
	var matchedActive *protocol.AgentTaskSummary
	for i := range cat.ActiveTasks {
		t := cat.ActiveTasks[i]
		if !isActiveAgentTaskStatus(t.Status) {
			continue
		}
		if tid := strings.TrimSpace(t.TaskID); tid != "" {
			activeSet[tid] = true
		}
		if rid := strings.TrimSpace(t.RunID); rid != "" {
			activeSet[rid] = true
		}
		if !isNonWorkerAgentTask(t) {
			continue
		}
		if (wantTaskID != "" && t.TaskID == wantTaskID) ||
			(wantRunID != "" && (t.RunID == wantRunID || t.TaskID == wantRunID)) ||
			(curConvID != "" && strings.TrimSpace(t.ConversationID) == curConvID) {
			cp := t
			matchedActive = &cp
		}
	}
	for _, bg := range as.backgroundRuns {
		if bg == nil || bg.finished {
			continue
		}
		if (bg.runID != "" && activeSet[bg.runID]) || (bg.taskID != "" && activeSet[bg.taskID]) {
			continue
		}
		if (wantRunID != "" && bg.runID == wantRunID) || (wantTaskID != "" && bg.taskID == wantTaskID) {
			continue
		}
		bg.finished = true
		if cid := strings.TrimSpace(bg.conversationID); cid != "" && cid != curConvID {
			as.markConversationUnreadDoneLocked(cid)
		}
	}

	if matchedActive != nil {
		tid := strings.TrimSpace(matchedActive.TaskID)
		rid := nonEmptyString(strings.TrimSpace(matchedActive.RunID), tid)
		delete(as.discardedRuns, tid)
		delete(as.discardedRuns, rid)
		ck.activeTaskID = tid
		as.activeRunID = rid
		if matchedActive.ConversationID != "" && as.conversationID == "" {
			as.conversationID = strings.TrimSpace(matchedActive.ConversationID)
		}
		subscribeTaskID = tid
		subscribeSinceSeq = ck.taskSeqs[tid]
		cs.reconcileSubscribedTaskBubblesLocked(as, *matchedActive)
		cs.startAgentElapsedTickerLocked(as)
	} else if wantTaskID != "" || wantRunID != "" {
		// Active run finished while offline! Settle local streaming bubble and
		// reload history_load to merge the completed turn cleanly.
		as.markBackgroundRunFinishedLocked(nonEmptyString(wantRunID, wantTaskID))
		if m := as.findMessageByRunLocked(wantRunID); m != nil {
			m.streaming = false
			m.activePhase = ""
			settleRunningToolsLocked(m, "success")
		}
		as.activeRunID = ""
		ck.activeTaskID = ""
		as.stopElapsedTickerLocked()
		nextQueued = cs.popNextQueuedOrSteerPromptLocked(false)
		if curConvID != "" {
			reqID := protocol.NewID()
			as.historyLoadReqID = reqID
			as.historyLoading = true
			loadHistoryReq = &protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryLoad,
				RequestID:      reqID,
				AgentID:        as.selectedAgentID,
				Cwd:            as.currentCwd,
				ConversationID: curConvID,
				Limit:          40,
			}
		} else if cat.SupportsTasks && wantTaskID != "" {
			subscribeTaskID = wantTaskID
			subscribeSinceSeq = ck.taskSeqs[wantTaskID]
		}
	}
	as.mu.Unlock()

	if subscribeTaskID != "" {
		_ = cs.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgTaskSubscribe,
			RequestID: "tsub-" + protocol.NewID()[:8],
			TaskID:    subscribeTaskID,
			SinceSeq:  subscribeSinceSeq,
		})
	}
	if loadHistoryReq != nil {
		if err := cs.sendAgentMsg(*loadHistoryReq); err != nil {
			as.mu.Lock()
			if as.historyLoadReqID == loadHistoryReq.RequestID {
				as.historyLoadReqID = ""
				as.historyLoading = false
			}
			as.mu.Unlock()
		}
	}
	if nextQueued != nil {
		go cs.sendAgentPromptWith(nextQueued.text, nextQueued.attachments, false)
	}
	cs.updateSessionUI(func() {})
}

func hasHostRecentSessionLocked(recent []protocol.AgentHistoryItem, agentID, convID string) bool {
	cid := strings.TrimSpace(convID)
	wantAgent := strings.TrimSpace(agentID)
	if cid == "" {
		return false
	}
	for _, h := range recent {
		if strings.TrimSpace(h.ConversationID) != cid {
			continue
		}
		if wantAgent != "" && strings.TrimSpace(h.AgentID) != "" && !strings.EqualFold(strings.TrimSpace(h.AgentID), wantAgent) {
			continue
		}
		return true
	}
	return false
}

func (cs *controllerSession) autoResumeFreshAgentSessionFromPrefs(
	as *sessionAgentState,
	cat *protocol.AgentCatalog,
) {
	if cs.guestMode {
		return
	}
	targetID := strings.TrimSpace(cs.targetID)
	if targetID == "" || cs.app == nil {
		return
	}
	last, hasLast := cs.app.agentLastDeviceSession(targetID)

	as.mu.Lock()
	if strings.TrimSpace(as.conversationID) != "" || len(as.messages) > 0 || as.activeRunID != "" {
		as.mu.Unlock()
		return
	}

	// 1) Check Catalog.ActiveTasks for any active non-worker task with a conversation ID
	// (preferring saved last.ConversationID, else most recent active task).
	var bestTask *protocol.AgentTaskSummary
	for i := range cat.ActiveTasks {
		t := cat.ActiveTasks[i]
		if !isActiveAgentTaskStatus(t.Status) || !isNonWorkerAgentTask(t) {
			continue
		}
		cid := strings.TrimSpace(t.ConversationID)
		if cid == "" {
			continue
		}
		if t.AgentID != "" && findSelectableAgentDescriptor(as.agents, t.AgentID) == nil {
			continue
		}
		if t.Cwd != "" && len(as.allowedRoots) > 0 && !uibridge.IsPathWithinAnyRoot(t.Cwd, as.allowedRoots) {
			continue
		}
		cp := t
		if hasLast && last.ConversationID != "" && cid == last.ConversationID {
			bestTask = &cp
			break
		}
		if bestTask == nil || cp.UpdatedAt > bestTask.UpdatedAt ||
			(cp.UpdatedAt == bestTask.UpdatedAt && cp.CreatedAt > bestTask.CreatedAt) {
			bestTask = &cp
		}
	}
	if bestTask != nil {
		as.upsertRecentSessionFromTaskLocked(*bestTask)
		resumeAgentID := nonEmptyString(strings.TrimSpace(bestTask.AgentID), as.selectedAgentID)
		resumeConvID := strings.TrimSpace(bestTask.ConversationID)
		as.mu.Unlock()
		cs.selectAgentHistoryFor(resumeAgentID, resumeConvID)
		return
	}

	// 2) Otherwise restore saved last workspace / agent / conversation if valid.
	if !hasLast {
		as.mu.Unlock()
		return
	}
	restoredCwd := false
	if last.Cwd != "" && len(as.allowedRoots) > 0 && uibridge.IsPathWithinAnyRoot(last.Cwd, as.allowedRoots) {
		as.currentCwd = last.Cwd
		as.browseDir = last.Cwd
		as.dirEntries = nil
		restoredCwd = true
	}
	restoredAgent := false
	wantAgentID := strings.TrimSpace(last.AgentID)
	if wantAgentID != "" {
		if desc := findSelectableAgentDescriptor(as.agents, wantAgentID); desc != nil {
			as.selectedAgentID = desc.ID
			as.selectedMode = resolveAgentMode(*desc, "")
			restoredAgent = true
		}
	}
	resumeConvID := ""
	resumeAgentID := as.selectedAgentID
	if wantConvID := strings.TrimSpace(last.ConversationID); wantConvID != "" {
		agentOK := wantAgentID == "" || (restoredAgent && strings.EqualFold(as.selectedAgentID, wantAgentID))
		cwdOK := strings.TrimSpace(last.Cwd) == "" || restoredCwd
		if agentOK && cwdOK && hasHostRecentSessionLocked(as.recentSessions, resumeAgentID, wantConvID) {
			resumeConvID = wantConvID
		}
	}
	as.mu.Unlock()

	if resumeConvID != "" {
		cs.selectAgentHistoryFor(resumeAgentID, resumeConvID)
		return
	}
	cs.updateSessionUI(func() {})
}

func (a *app) agentLastDeviceSession(targetID string) (AgentLastDeviceSession, bool) {
	key := strings.TrimSpace(targetID)
	if a == nil || key == "" {
		return AgentLastDeviceSession{}, false
	}
	a.sidebarWidthMu.Lock()
	defer a.sidebarWidthMu.Unlock()
	if len(a.localPrefs.AgentLastSessions) == 0 {
		return AgentLastDeviceSession{}, false
	}
	s, ok := a.localPrefs.AgentLastSessions[key]
	return s, ok
}

func (cs *controllerSession) persistAgentLastSession() {
	if cs == nil || cs.app == nil || cs.agent == nil || cs.guestMode {
		return
	}
	targetID := strings.TrimSpace(cs.targetID)
	if targetID == "" {
		return
	}
	cs.agent.mu.Lock()
	cwd := strings.TrimSpace(cs.agent.currentCwd)
	agentID := strings.TrimSpace(cs.agent.selectedAgentID)
	convID := strings.TrimSpace(cs.agent.conversationID)
	cs.agent.mu.Unlock()
	if cwd == "" && agentID == "" && convID == "" {
		return
	}

	a := cs.app
	a.sidebarWidthMu.Lock()
	if a.localPrefs.AgentLastSessions == nil {
		a.localPrefs.AgentLastSessions = make(map[string]AgentLastDeviceSession)
	}
	prev := a.localPrefs.AgentLastSessions[targetID]
	if prev.Cwd == cwd && prev.AgentID == agentID && prev.ConversationID == convID {
		a.sidebarWidthMu.Unlock()
		return
	}
	a.localPrefs.AgentLastSessions[targetID] = AgentLastDeviceSession{
		Cwd:            cwd,
		AgentID:        agentID,
		ConversationID: convID,
		UpdatedAt:      time.Now().Unix(),
	}
	a.scheduleLocalPrefsSaveLocked(agentSidebarWidthSaveDelay)
	a.sidebarWidthMu.Unlock()
}

// --- Background Conversation Live Statuses, Timeline Toggles, Sticky Scroll & IME ---

func (as *sessionAgentState) markConversationUnreadDoneLocked(convID string) {
	cid := strings.TrimSpace(convID)
	if as == nil || cid == "" || cid == strings.TrimSpace(as.conversationID) {
		return
	}
	if as.unreadDoneConvs == nil {
		as.unreadDoneConvs = make(map[string]bool)
	}
	as.unreadDoneConvs[cid] = true
}

func (as *sessionAgentState) clearConversationUnreadDoneLocked(convID string) {
	cid := strings.TrimSpace(convID)
	if as == nil || cid == "" || len(as.unreadDoneConvs) == 0 {
		return
	}
	delete(as.unreadDoneConvs, cid)
}

func conversationStatusPriority(status string) int {
	switch status {
	case "awaiting_approval":
		return 4
	case "awaiting_input":
		return 3
	case "running":
		return 2
	case "unread_done":
		return 1
	default:
		return 0
	}
}

func (as *sessionAgentState) computeConversationLiveStatusesLocked() map[string]string {
	out := make(map[string]string)
	setStatus := func(cid, st string) {
		cid = strings.TrimSpace(cid)
		if cid == "" || st == "" {
			return
		}
		if conversationStatusPriority(st) > conversationStatusPriority(out[cid]) {
			out[cid] = st
		}
	}

	curCID := strings.TrimSpace(as.conversationID)
	for cid, unread := range as.unreadDoneConvs {
		if unread && cid != curCID {
			setStatus(cid, "unread_done")
		}
	}
	for _, bg := range as.backgroundRuns {
		if bg != nil && !bg.finished && strings.TrimSpace(bg.conversationID) != "" {
			setStatus(bg.conversationID, "running")
		}
	}
	if as.cockpit != nil {
		for _, t := range as.cockpit.tasks {
			if !isNonWorkerAgentTask(t) {
				continue
			}
			cid := strings.TrimSpace(t.ConversationID)
			if cid == "" {
				continue
			}
			st := strings.ToLower(strings.TrimSpace(t.Status))
			switch {
			case st == protocol.AgentTaskStatusAwaitingApproval || (t.PendingApproval != nil && strings.TrimSpace(t.PendingApproval.Decision) == ""):
				setStatus(cid, "awaiting_approval")
			case st == protocol.AgentTaskStatusAwaitingInput || (t.PendingQuestion != nil && strings.TrimSpace(t.PendingQuestion.Status) == ""):
				setStatus(cid, "awaiting_input")
			case st == protocol.AgentTaskStatusRunning:
				setStatus(cid, "running")
			}
		}
	}
	if (as.activeRunID != "" || as.externalInProgress) && curCID != "" {
		setStatus(curCID, "running")
	}
	return out
}

func (cs *controllerSession) toggleAgentTimelineGroup(msgID, groupKey string) {
	as := cs.ensureAgentState()
	key := strings.TrimSpace(groupKey)
	if as == nil || strings.TrimSpace(msgID) == "" || key == "" {
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m == nil || m.id != msgID {
			continue
		}
		if m.blockExpanded == nil {
			m.blockExpanded = make(map[string]bool)
		}
		if cur, exists := m.blockExpanded[key]; exists {
			m.blockExpanded[key] = !cur
		} else if strings.Contains(key, ":think:") {
			m.blockExpanded[key] = !m.thinkingExpanded
		} else if m.toolsUserToggled {
			m.blockExpanded[key] = !m.toolsExpanded
		} else if m.streaming && isToolGroupStreamingLocked(m, key) {
			m.blockExpanded[key] = false
		} else {
			m.blockExpanded[key] = true
		}
		break
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func isToolGroupStreamingLocked(m *agentChatMessage, groupKey string) bool {
	if m == nil {
		return false
	}
	prefix := m.id + ":tgrp:"
	if !strings.HasPrefix(groupKey, prefix) {
		return false
	}
	firstID := strings.TrimPrefix(groupKey, prefix)
	toolStatus := make(map[string]string, len(m.tools))
	for _, tc := range m.tools {
		if tc != nil && tc.id != "" {
			toolStatus[tc.id] = tc.status
		}
	}
	approvalDecision := make(map[string]string, len(m.approvals)+1)
	for _, ap := range m.approvals {
		if ap != nil {
			if id := strings.TrimSpace(ap.ID); id != "" {
				approvalDecision[id] = strings.TrimSpace(ap.Decision)
			}
		}
	}
	if m.approval != nil {
		if id := strings.TrimSpace(m.approval.ID); id != "" {
			if _, exists := approvalDecision[id]; !exists {
				approvalDecision[id] = strings.TrimSpace(m.approval.Decision)
			}
		}
	}
	seenApprovals := make(map[string]bool, len(approvalDecision))
	inGroup := false
	for _, blk := range m.blocks {
		if blk.kind == "tool" {
			if blk.toolID == firstID {
				inGroup = true
			}
			if inGroup && toolStatus[blk.toolID] == "running" {
				return true
			}
			continue
		}
		if blk.kind == "approval" {
			apID := strings.TrimSpace(blk.approvalID)
			if apID != "" && !seenApprovals[apID] {
				if dec, ok := approvalDecision[apID]; ok {
					seenApprovals[apID] = true
					if inGroup && dec == "" {
						break
					}
				}
			}
			continue
		}
		if inGroup {
			break
		}
	}
	if !inGroup && len(m.blocks) == 0 {
		for _, tc := range m.tools {
			if tc != nil && tc.status == "running" {
				return true
			}
		}
	}
	return false
}

func (cs *controllerSession) toggleAgentToolFullOutput(msgID, toolID string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(msgID) == "" || strings.TrimSpace(toolID) == "" {
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m != nil && m.id == msgID {
			for _, tc := range m.tools {
				if tc != nil && tc.id == toolID {
					tc.fullOutput = !tc.fullOutput
					break
				}
			}
			break
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) scrollAgentChatToBottom() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.chatForceScrollBottom = true
	as.chatScrollTracker.AutoFollow = true
	as.chatScrollTracker.HasNewOutput = false
	as.chatScroll.Y = math.MaxFloat32
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) observeAgentComposerInput(ev ui.InputEvent) {
	if cs == nil || cs.agent == nil {
		return
	}
	switch ev.Kind {
	case ui.InputCompose:
		cs.agent.composerIMEComposing.Store(ev.Text != "")
	case ui.InputText:
		cs.agent.composerIMEComposing.Store(false)
	}
}

func (cs *controllerSession) isAgentComposerIMEComposing() bool {
	if cs == nil {
		return false
	}
	if cs.isIMEComposing() {
		return true
	}
	return cs.agent != nil && cs.agent.composerIMEComposing.Load()
}
