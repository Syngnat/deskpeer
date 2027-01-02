package main

import (
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
)

const agentSidebarWidthSaveDelay = 180 * time.Millisecond

func (a *app) agentSidebarWidth() float32 {
	if a == nil {
		return uibridge.DefaultAgentSidebarWidth
	}
	a.sidebarWidthMu.Lock()
	w := a.localPrefs.AgentSidebarWidth
	a.sidebarWidthMu.Unlock()
	return uibridge.ClampAgentSidebarWidth(float32(w))
}

func (a *app) agentSidebarHideEmptyWorkspaces() bool {
	if a == nil {
		return true
	}
	a.sidebarWidthMu.Lock()
	hide := true
	if a.localPrefs.AgentSidebarHideEmptyInit {
		hide = a.localPrefs.AgentSidebarHideEmpty
	}
	a.sidebarWidthMu.Unlock()
	return hide
}

func (a *app) agentSidebarArchiveFilter() string {
	if a == nil {
		return "active"
	}
	a.sidebarWidthMu.Lock()
	raw := a.localPrefs.AgentSidebarArchiveFilter
	a.sidebarWidthMu.Unlock()
	if strings.TrimSpace(raw) == "" {
		return "active"
	}
	return normalizeAgentSidebarArchiveFilter(raw)
}

func cloneLocalUIPrefs(src LocalUIPrefs) LocalUIPrefs {
	snap := src
	if len(src.RecentDialCodes) > 0 {
		snap.RecentDialCodes = append([]RecentDialEntry(nil), src.RecentDialCodes...)
	}
	if len(src.AgentLastSessions) > 0 {
		copied := make(map[string]AgentLastDeviceSession, len(src.AgentLastSessions))
		for k, v := range src.AgentLastSessions {
			copied[k] = v
		}
		snap.AgentLastSessions = copied
	}
	if len(src.PreferredWakeRelays) > 0 {
		copied := make(map[string]string, len(src.PreferredWakeRelays))
		for k, v := range src.PreferredWakeRelays {
			copied[k] = v
		}
		snap.PreferredWakeRelays = copied
	}
	return snap
}

func (a *app) writeLocalPrefsSerialized() {
	if a == nil {
		return
	}
	a.localPrefsWriteMu.Lock()
	defer a.localPrefsWriteMu.Unlock()
	a.sidebarWidthMu.Lock()
	snap := cloneLocalUIPrefs(a.localPrefs)
	a.sidebarWidthMu.Unlock()
	_ = saveLocalPrefs(snap)
}

func (a *app) scheduleLocalPrefsSaveLocked(delay time.Duration) {
	if a.sidebarWidthTimer != nil {
		a.sidebarWidthTimer.Stop()
		a.sidebarWidthTimer = nil
	}
	a.sidebarWidthSnap = cloneLocalUIPrefs(a.localPrefs)
	a.sidebarWidthPending = true
	a.sidebarWidthTimer = time.AfterFunc(delay, a.flushPendingSidebarWidth)
}

func (a *app) persistAgentSidebarFilters(hideEmpty bool, archiveFilter string) {
	if a == nil {
		return
	}
	norm := normalizeAgentSidebarArchiveFilter(archiveFilter)
	a.sidebarWidthMu.Lock()
	changed := !a.localPrefs.AgentSidebarHideEmptyInit ||
		a.localPrefs.AgentSidebarHideEmpty != hideEmpty ||
		normalizeAgentSidebarArchiveFilter(a.localPrefs.AgentSidebarArchiveFilter) != norm
	a.localPrefs.AgentSidebarHideEmpty = hideEmpty
	a.localPrefs.AgentSidebarHideEmptyInit = true
	a.localPrefs.AgentSidebarArchiveFilter = norm
	if a.sidebarWidthPending {
		a.sidebarWidthSnap.AgentSidebarHideEmpty = hideEmpty
		a.sidebarWidthSnap.AgentSidebarHideEmptyInit = true
		a.sidebarWidthSnap.AgentSidebarArchiveFilter = norm
	}
	a.sidebarWidthMu.Unlock()
	if changed {
		a.writeLocalPrefsSerialized()
	}
}

func (a *app) persistAgentSidebarWidth(width float32, immediate bool) {
	if a == nil {
		return
	}
	clamped := int(uibridge.ClampAgentSidebarWidth(width))

	a.sidebarWidthMu.Lock()
	a.localPrefs.AgentSidebarWidth = clamped
	if immediate {
		if a.sidebarWidthTimer != nil {
			a.sidebarWidthTimer.Stop()
			a.sidebarWidthTimer = nil
		}
		a.sidebarWidthPending = false
		a.sidebarWidthMu.Unlock()
		a.writeLocalPrefsSerialized()
		return
	}
	a.scheduleLocalPrefsSaveLocked(agentSidebarWidthSaveDelay)
	a.sidebarWidthMu.Unlock()
}

func (a *app) flushPendingSidebarWidth() {
	if a == nil {
		return
	}
	a.sidebarWidthMu.Lock()
	if !a.sidebarWidthPending {
		if a.sidebarWidthTimer != nil {
			a.sidebarWidthTimer.Stop()
			a.sidebarWidthTimer = nil
		}
		a.sidebarWidthMu.Unlock()
		return
	}
	a.sidebarWidthPending = false
	if a.sidebarWidthTimer != nil {
		a.sidebarWidthTimer.Stop()
		a.sidebarWidthTimer = nil
	}
	a.sidebarWidthMu.Unlock()
	a.writeLocalPrefsSerialized()
}

func (cs *controllerSession) setAgentSidebarWidth(width float32) {
	cs.setAgentSidebarWidthWithMode(width, false)
}

func (cs *controllerSession) setAgentSidebarWidthWithMode(width float32, immediate bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	clamped := uibridge.ClampAgentSidebarWidth(width)
	as.mu.Lock()
	changed := as.sidebarWidth != clamped
	as.sidebarWidth = clamped
	as.mu.Unlock()
	if cs.app != nil {
		cs.app.persistAgentSidebarWidth(clamped, immediate)
	}
	if changed {
		cs.markUIStateDirty()
	}
}

func (cs *controllerSession) loadAgentSidebarPrefsLocked(as *sessionAgentState) {
	if as == nil || as.sidebarPrefsLoaded {
		return
	}
	if cs.app != nil {
		as.sidebarHideEmpty = cs.app.agentSidebarHideEmptyWorkspaces()
		as.archiveFilter = cs.app.agentSidebarArchiveFilter()
	}
	if strings.TrimSpace(as.archiveFilter) == "" {
		as.archiveFilter = "active"
	}
	as.sidebarPrefsLoaded = true
}

func (cs *controllerSession) setAgentSidebarShowEmpty(show bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cs.loadAgentSidebarPrefsLocked(as)
	hide := !show
	changed := as.sidebarHideEmpty != hide
	as.sidebarHideEmpty = hide
	archive := as.archiveFilter
	as.mu.Unlock()
	if changed {
		if cs.app != nil {
			cs.app.persistAgentSidebarFilters(hide, archive)
		}
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) setAgentArchiveFilter(filter string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	norm := normalizeAgentSidebarArchiveFilter(filter)
	as.mu.Lock()
	cs.loadAgentSidebarPrefsLocked(as)
	changed := as.archiveFilter != norm
	as.archiveFilter = norm
	hide := as.sidebarHideEmpty
	as.mu.Unlock()
	if !changed {
		return
	}
	if cs.app != nil {
		cs.app.persistAgentSidebarFilters(hide, norm)
	}
	cs.requestAgentHistoryForCurrent()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentSidebar() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.sidebarOpen = !as.sidebarOpen
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentSidebarOpen(open bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.sidebarOpen = open
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentOverview() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.overviewOpen = !as.overviewOpen
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentOverviewSection(section string) {
	as := cs.ensureAgentState()
	key := strings.TrimSpace(section)
	if as == nil || key == "" {
		return
	}
	var fetchDiff, fetchTasks, fetchCrossReview bool
	as.mu.Lock()
	if as.overviewExpanded == nil {
		as.overviewExpanded = make(map[string]bool)
	}
	next := !uibridge.IsOverviewSectionExpanded(as.overviewExpanded, key)
	as.overviewExpanded[key] = next
	if next {
		ck := as.ensureCockpitLocked()
		switch key {
		case uibridge.OverviewSectionReview:
			if strings.TrimSpace(as.currentCwd) != "" && !ck.diffLoading {
				fetchDiff = true
			}
		case uibridge.OverviewSectionTasks:
			if !ck.tasksLoading {
				fetchTasks = true
			}
		case uibridge.OverviewSectionCrossReview:
			if strings.TrimSpace(as.currentCwd) != "" && !ck.reviewLoading && ck.review == nil && ck.reviewErr == "" {
				fetchCrossReview = true
			}
		}
	}
	as.mu.Unlock()
	if fetchDiff {
		cs.requestAgentDiff()
		return
	}
	if fetchTasks {
		cs.refreshAgentTasks()
		return
	}
	if fetchCrossReview {
		cs.runAgentCrossReviewInline("")
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) scrollToAgentMessage(msgID string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(msgID) == "" {
		return
	}
	as.mu.Lock()
	as.scrollToMessageID = msgID
	as.activeTimelineMsgID = msgID
	as.chatForceScrollBottom = false
	as.chatScrollAppliedSeq = as.chatScrollSeq
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentSidebarGroup(path string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	as.mu.Lock()
	if as.sidebarCollapsed == nil {
		as.sidebarCollapsed = make(map[string]bool)
	}
	as.sidebarCollapsed[path] = !as.sidebarCollapsed[path]
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentSidebarShowAll(path string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	as.mu.Lock()
	if as.sidebarShowAll == nil {
		as.sidebarShowAll = make(map[string]bool)
	}
	as.sidebarShowAll[path] = !as.sidebarShowAll[path]
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentSidebarAddRoot() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.sidebarAddRootOpen = !as.sidebarAddRootOpen
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentSidebarQuery(query string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.sidebarQuery = query
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) startNewAgentChatInWorkspace(cwd string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	trimmed := strings.TrimSpace(cwd)
	var cancelUploads []string
	var reopenPTY bool
	var closePTY bool
	var cwdChanged bool
	var refreshDiff, refreshGit, refreshWT, refreshCtx bool

	as.mu.Lock()
	as.detachActiveRunForNavigationLocked()
	as.settleExternalLiveHistoryLocked()
	as.discardVisibleRunsLocked()
	as.stopElapsedTickerLocked()
	if trimmed != "" {
		cwdChanged = as.currentCwd != trimmed
		as.currentCwd = trimmed
		as.browseDir = trimmed
		as.dirEntries = nil
		as.dirPickerOpen = false
	}
	as.clearQueueAndSteerLocked()
	as.externalInProgress = false
	as.activeWorktreePath = ""
	as.activeWorktreeBranch = ""
	if cwdChanged {
		refreshDiff, refreshGit, refreshWT, refreshCtx = as.resetWorkspaceScopedCockpitLocked()
	}
	cancelUploads = cs.clearAgentPendingAttachmentsLocked()
	as.conversationID = ""
	as.historyLoadReqID = ""
	as.historyLoading = false
	as.historyHasMore = false
	as.messages = nil
	as.errText = ""
	as.statusBanner = ""
	as.historyOpen = false
	as.composerFocusPending = true
	as.chatForceScrollBottom = true
	as.chatScrollTracker.AutoFollow = true
	as.chatScrollTracker.HasNewOutput = false
	as.resetCrewNavigationLocked(true)
	if as.viewMode == 1 {
		reopenPTY = true
	} else if as.ptyOpenSent.Load() {
		closePTY = true
	}
	as.mu.Unlock()

	cs.persistAgentLastSession()
	cs.sendCancelUploads(cancelUploads)
	if cwdChanged {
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
