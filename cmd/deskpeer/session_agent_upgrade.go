package main

import (
	"fmt"
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
)

type agentQueuedPrompt struct {
	text        string
	attachments []uibridge.AgentAttachmentState
}

type agentUpgradeState struct {
	queue        []agentQueuedPrompt
	steerPending *agentQueuedPrompt

	manageOpen         bool
	canManageAgents    bool
	allowExternalGuest bool
	manageBusy         bool
	manageStatus       string
	manageErr          string
	manageAddOpen      bool
	manageDraftName    string
	manageDraftBinary  string
	manageDraftMode    int
	manageDraftArgs    string
	manageShowUnavail  bool

	gitStatus    *protocol.AgentGitStatus
	gitReqID     string
	gitBusy      bool
	gitStatusMsg string
	gitErr       string
	commitDraft  string
	branchDraft  string
	createBranch bool

	useWorktree   bool
	arenaOpen     bool
	arenaSelected map[string]bool
	arenaPrompt   string
	arenaBusy     bool
	arenaStatus   string
	arenaErr      string
	arenaEntries  []protocol.AgentArenaEntry
	worktrees     []protocol.AgentWorktreeInfo
	worktreeReqID string

	contextOpen    bool
	contextLoading bool
	contextErr     string
	context        *protocol.AgentWorkspaceContext
	contextReqID   string
}

func (ck *agentCockpitState) ensureUpgradeLocked() *agentUpgradeState {
	if ck.upgrade == nil {
		ck.upgrade = &agentUpgradeState{
			arenaSelected: make(map[string]bool),
		}
	}
	return ck.upgrade
}

func (cs *controllerSession) handleAgentUpgradeCatalogLocked(cat *protocol.AgentCatalog) {
	if cs == nil || cs.agent == nil || cat == nil {
		return
	}
	up := cs.agent.ensureCockpitLocked().ensureUpgradeLocked()
	up.canManageAgents = cat.CanManageAgents || cat.CanManageRoots
	up.allowExternalGuest = cat.AllowExternalGuest
}

func (cs *controllerSession) handleAgentUpgradeMessage(msg protocol.AgentMessage) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	switch msg.Type {
	case protocol.AgentMsgManageAgentResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.manageBusy = false
		if msg.OK {
			up.manageStatus = msg.Message
			up.manageErr = ""
			if msg.ManageAction == protocol.AgentManageUpsertCustom {
				up.manageAddOpen = false
				up.manageDraftName = ""
				up.manageDraftBinary = ""
				up.manageDraftArgs = ""
			}
		} else {
			up.manageErr = firstNonEmptyStr(msg.Error, msg.Message, tr("Failed to update host AI Agent settings."))
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgGitStatusResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		if msg.RequestID != "" && up.gitReqID != "" && msg.RequestID != up.gitReqID {
			as.mu.Unlock()
			return true
		}
		up.gitBusy = false
		if msg.GitStatus != nil {
			cp := *msg.GitStatus
			up.gitStatus = &cp
			up.gitErr = ""
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgGitActionResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		if msg.RequestID != "" && up.gitReqID != "" && strings.HasPrefix(up.gitReqID, "stale-") {
			as.mu.Unlock()
			return true
		}
		up.gitBusy = false
		if msg.GitStatus != nil {
			cp := *msg.GitStatus
			up.gitStatus = &cp
		}
		if msg.OK {
			up.gitStatusMsg = msg.Message
			up.gitErr = ""
			if msg.CommitSHA != "" {
				up.commitDraft = ""
			}
			if msg.Branch != "" {
				up.branchDraft = ""
				up.createBranch = false
			}
		} else {
			up.gitErr = firstNonEmptyStr(msg.Error, msg.Message)
		}
		as.mu.Unlock()
		cs.requestAgentDiff()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgArenaResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.arenaBusy = false
		up.arenaEntries = append([]protocol.AgentArenaEntry(nil), msg.ArenaEntries...)
		if msg.OK {
			up.arenaStatus = msg.Message
			up.arenaErr = ""
		} else {
			up.arenaErr = firstNonEmptyStr(msg.Error, msg.Message)
		}
		as.mu.Unlock()
		cs.requestAgentWorktrees()
		cs.refreshAgentTasks()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgWorktreeListResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		if msg.RequestID != "" && up.worktreeReqID != "" && msg.RequestID != up.worktreeReqID {
			as.mu.Unlock()
			return true
		}
		up.worktrees = append([]protocol.AgentWorktreeInfo(nil), msg.Worktrees...)
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgWorktreeActionResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		if msg.RequestID != "" && up.worktreeReqID != "" && strings.HasPrefix(up.worktreeReqID, "stale-") {
			as.mu.Unlock()
			return true
		}
		up.arenaBusy = false
		if msg.Worktrees != nil {
			up.worktrees = append([]protocol.AgentWorktreeInfo(nil), msg.Worktrees...)
		}
		if msg.OK {
			up.arenaStatus = msg.Message
			up.arenaErr = ""
			if activeWT := strings.TrimSpace(as.activeWorktreePath); activeWT != "" {
				actionWT := strings.TrimSpace(msg.WorktreePath)
				matched := actionWT == "" ||
					uibridge.PathsMatchOrSubdir(activeWT, actionWT) ||
					uibridge.PathsMatchOrSubdir(actionWT, activeWT)
				if !matched && msg.Worktrees != nil {
					stillPresent := false
					for _, wt := range msg.Worktrees {
						if uibridge.PathsMatchOrSubdir(activeWT, wt.Path) || uibridge.PathsMatchOrSubdir(wt.Path, activeWT) {
							stillPresent = true
							break
						}
					}
					matched = !stillPresent
				}
				if matched {
					as.activeWorktreePath = ""
					as.activeWorktreeBranch = ""
				}
			}
		} else {
			up.arenaErr = firstNonEmptyStr(msg.Error, msg.Message)
		}
		as.mu.Unlock()
		cs.requestAgentDiff()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgWorkspaceContextResult:
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		if msg.RequestID != "" && up.contextReqID != "" && msg.RequestID != up.contextReqID {
			as.mu.Unlock()
			return true
		}
		up.contextLoading = false
		if msg.WorkspaceContext != nil {
			cp := *msg.WorkspaceContext
			up.context = &cp
			up.contextErr = ""
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return true

	case protocol.AgentMsgSessionMetaResult:
		cs.requestAgentHistoryForCurrent()
		cs.updateSessionUI(func() {})
		return true
	}
	return false
}

// --- Queue & Steer ---

func collectStagedQueueAttachmentsLocked(as *sessionAgentState) ([]uibridge.AgentAttachmentState, bool) {
	if as == nil || len(as.pendingAttachments) == 0 {
		return nil, true
	}
	out := make([]uibridge.AgentAttachmentState, 0, len(as.pendingAttachments))
	for _, att := range as.pendingAttachments {
		if att.uploading {
			as.errText = tr("Wait for attachments to finish uploading before sending.")
			return nil, false
		}
		if strings.TrimSpace(att.errText) != "" || !att.ready {
			as.errText = tr("Retry or remove failed attachments before sending.")
			return nil, false
		}
		out = append(out, att.toBridge())
	}
	return out, true
}

func formatQueuedPromptSummary(item agentQueuedPrompt) string {
	txt := strings.TrimSpace(item.text)
	if len(item.attachments) == 0 {
		return txt
	}
	if txt != "" {
		return fmt.Sprintf("%s (+%d)", txt, len(item.attachments))
	}
	names := make([]string, 0, len(item.attachments))
	for _, att := range item.attachments {
		if n := strings.TrimSpace(att.Name); n != "" {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("(+%d)", len(item.attachments))
}

func (cs *controllerSession) enqueueAgentPrompt(raw string) {
	_ = cs.enqueueAgentPromptResult(raw)
}

func (cs *controllerSession) enqueueAgentPromptResult(raw string) bool {
	text := strings.TrimSpace(raw)
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	as.mu.Lock()
	staged, ok := collectStagedQueueAttachmentsLocked(as)
	if !ok {
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return false
	}
	if text == "" && len(staged) == 0 {
		as.mu.Unlock()
		return false
	}
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	if as.activeRunID == "" && !as.externalInProgress {
		as.draft = text
		as.mu.Unlock()
		return cs.sendAgentPromptWith(text, nil, true)
	}
	if len(up.queue) >= 8 {
		as.mu.Unlock()
		return false
	}
	up.queue = append(up.queue, agentQueuedPrompt{
		text:        text,
		attachments: staged,
	})
	as.draft = ""
	as.pendingAttachments = nil
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	return true
}

func (cs *controllerSession) removeQueuedAgentPrompt(idx int) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	if idx >= 0 && idx < len(up.queue) {
		up.queue = append(up.queue[:idx], up.queue[idx+1:]...)
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) clearQueuedAgentPrompts() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	up.queue = nil
	up.steerPending = nil
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) steerAgentPrompt(raw string) {
	text := strings.TrimSpace(raw)
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	staged, ok := collectStagedQueueAttachmentsLocked(as)
	if !ok {
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	if text == "" && len(staged) == 0 {
		as.mu.Unlock()
		return
	}
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	running := as.activeRunID != ""
	if !running {
		as.draft = text
		as.mu.Unlock()
		cs.sendAgentPromptWith(text, nil, true)
		return
	}
	up.steerPending = &agentQueuedPrompt{
		text:        text,
		attachments: staged,
	}
	as.draft = ""
	as.pendingAttachments = nil
	as.errText = ""
	as.mu.Unlock()
	cs.cancelAgentRunInternal(true)
	cs.updateSessionUI(func() {})
}

func (as *sessionAgentState) clearQueueAndSteerLocked() {
	if as == nil || as.cockpit == nil || as.cockpit.upgrade == nil {
		return
	}
	as.cockpit.upgrade.queue = nil
	as.cockpit.upgrade.steerPending = nil
}

func (cs *controllerSession) popNextQueuedOrSteerPromptLocked(wasCancelled bool) *agentQueuedPrompt {
	as := cs.agent
	if as == nil || as.cockpit == nil || as.cockpit.upgrade == nil {
		return nil
	}
	up := as.cockpit.upgrade
	if up.steerPending != nil && (strings.TrimSpace(up.steerPending.text) != "" || len(up.steerPending.attachments) > 0) {
		next := *up.steerPending
		next.text = strings.TrimSpace(next.text)
		up.steerPending = nil
		return &next
	}
	up.steerPending = nil
	if wasCancelled {
		// User manually stopped the run; do not auto-fire remaining queued prompts.
		return nil
	}
	if len(up.queue) > 0 {
		next := up.queue[0]
		next.text = strings.TrimSpace(next.text)
		up.queue = up.queue[1:]
		if next.text != "" || len(next.attachments) > 0 {
			return &next
		}
	}
	return nil
}

func (cs *controllerSession) handleArenaStreamEventLocked(as *sessionAgentState, runID string, ev *protocol.AgentStreamEvent) (matched bool, refreshWorktrees bool) {
	if as == nil || ev == nil || runID == "" || as.cockpit == nil || as.cockpit.upgrade == nil {
		return false, false
	}
	up := as.cockpit.upgrade
	idx := -1
	for i := range up.arenaEntries {
		if up.arenaEntries[i].RunID == runID || (up.arenaEntries[i].TaskID != "" && up.arenaEntries[i].TaskID == runID) {
			idx = i
			break
		}
	}
	if idx < 0 {
		if strings.HasPrefix(runID, "arena-") && runID != as.activeRunID {
			return true, false
		}
		return false, false
	}
	switch ev.Kind {
	case protocol.AgentEventTurnDone:
		if strings.EqualFold(strings.TrimSpace(ev.Status), "cancelled") {
			up.arenaEntries[idx].Status = protocol.AgentTaskStatusCancelled
		} else if ev.ExitCode != 0 || strings.TrimSpace(ev.Error) != "" {
			up.arenaEntries[idx].Status = protocol.AgentTaskStatusError
			up.arenaEntries[idx].Error = strings.TrimSpace(ev.Error)
		} else {
			up.arenaEntries[idx].Status = protocol.AgentTaskStatusDone
		}
		return true, true
	case protocol.AgentEventError:
		up.arenaEntries[idx].Status = protocol.AgentTaskStatusError
		up.arenaEntries[idx].Error = firstNonEmptyStr(ev.Error, ev.Text, tr("Agent execution failed."))
		return true, true
	}
	return true, false
}

func (cs *controllerSession) handleArenaRunErrorLocked(as *sessionAgentState, runID, errText string) bool {
	if as == nil || runID == "" || as.cockpit == nil || as.cockpit.upgrade == nil {
		return false
	}
	up := as.cockpit.upgrade
	for i := range up.arenaEntries {
		if up.arenaEntries[i].RunID == runID || (up.arenaEntries[i].TaskID != "" && up.arenaEntries[i].TaskID == runID) {
			up.arenaEntries[i].Status = protocol.AgentTaskStatusError
			up.arenaEntries[i].Error = errText
			return true
		}
	}
	return strings.HasPrefix(runID, "arena-") && runID != as.activeRunID
}

func (cs *controllerSession) handleAgentUpgradeErrorLocked(msg protocol.AgentMessage, errText string) bool {
	as := cs.agent
	if as == nil || as.cockpit == nil || as.cockpit.upgrade == nil {
		return false
	}
	up := as.cockpit.upgrade
	reqID := strings.TrimSpace(msg.RequestID)
	switch {
	case strings.HasPrefix(reqID, "mgr-"):
		up.manageBusy = false
		up.manageErr = errText
		return true
	case strings.HasPrefix(reqID, "gst-"),
		strings.HasPrefix(reqID, "gs-"),
		strings.HasPrefix(reqID, "gc-"),
		strings.HasPrefix(reqID, "gco-"):
		up.gitBusy = false
		up.gitErr = errText
		return true
	case strings.HasPrefix(reqID, "ar-"),
		strings.HasPrefix(reqID, "wtl-"),
		strings.HasPrefix(reqID, "wta-"):
		up.arenaBusy = false
		up.arenaErr = errText
		return true
	case strings.HasPrefix(reqID, "ctx-"):
		up.contextLoading = false
		up.contextErr = errText
		return true
	case strings.HasPrefix(reqID, "meta-"):
		as.errText = errText
		return true
	case reqID == "" && strings.TrimSpace(msg.RunID) == "":
		up.manageBusy = false
		up.gitBusy = false
		up.arenaBusy = false
		up.contextLoading = false
	}
	return false
}

// --- Remote Host Agent Manager ---

func (cs *controllerSession) sendAgentManage(action string, payload *protocol.AgentManagePayload) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	up.manageBusy = true
	up.manageErr = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:          protocol.AgentMsgManageAgent,
		RequestID:     "mgr-" + protocol.NewID()[:8],
		ManageAction:  action,
		ManagePayload: payload,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.manageBusy = false
		up.manageErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) submitManageAddCustom() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	name := strings.TrimSpace(up.manageDraftName)
	bin := strings.TrimSpace(up.manageDraftBinary)
	modeIdx := up.manageDraftMode
	rawArgs := strings.TrimSpace(up.manageDraftArgs)
	as.mu.Unlock()
	if name == "" || bin == "" {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.manageErr = tr("Agent name and binary path are required.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	args := strings.Fields(rawArgs)
	pl := &protocol.AgentManagePayload{
		Name:       name,
		BinaryPath: bin,
	}
	switch modeIdx {
	case 0:
		pl.CustomMode = agentcli.CustomModeACP
		if len(args) == 0 {
			args = []string{"acp"}
		}
		pl.ACPArgs = args
	case 1:
		pl.CustomMode = agentcli.CustomModePromptFlag
		if len(args) == 0 {
			args = []string{"--prompt", "{{prompt}}"}
		}
		pl.PromptArgs = args
	default:
		pl.CustomMode = agentcli.CustomModePTYOnly
		pl.PTYArgs = args
	}
	cs.sendAgentManage(protocol.AgentManageUpsertCustom, pl)
}

// --- Complete Git Loop ---

func (cs *controllerSession) requestAgentGitStatus() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := "gst-" + protocol.NewID()[:8]
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	if cwd == "" {
		as.mu.Unlock()
		return
	}
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	up.gitReqID = reqID
	up.gitBusy = true
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitStatus,
		RequestID: reqID,
		Cwd:       cwd,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.gitBusy = false
		up.gitErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) stageAgentGitFile(relPath string, stage bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := "gs-" + protocol.NewID()[:8]
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	if cwd == "" {
		as.mu.Unlock()
		return
	}
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	up.gitReqID = reqID
	up.gitBusy = true
	up.gitErr = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitStage,
		RequestID: reqID,
		Cwd:       cwd,
		Path:      relPath,
		Staged:    stage,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.gitBusy = false
		up.gitErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) submitAgentGitCommit() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := "gc-" + protocol.NewID()[:8]
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	msg := strings.TrimSpace(up.commitDraft)
	if cwd == "" || msg == "" {
		if msg == "" {
			up.gitErr = tr("Enter a commit message first.")
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	up.gitReqID = reqID
	up.gitBusy = true
	up.gitErr = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:          protocol.AgentMsgGitCommit,
		RequestID:     reqID,
		Cwd:           cwd,
		CommitMessage: msg,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.gitBusy = false
		up.gitErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) submitAgentGitCheckout(branch string, create bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := "gco-" + protocol.NewID()[:8]
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	if strings.TrimSpace(branch) == "" {
		branch = strings.TrimSpace(up.branchDraft)
	}
	if cwd == "" || branch == "" {
		if branch == "" {
			up.gitErr = tr("Enter a branch name.")
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	up.gitReqID = reqID
	up.gitBusy = true
	up.gitErr = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgGitCheckout,
		RequestID:    reqID,
		Cwd:          cwd,
		Branch:       branch,
		CreateBranch: create,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.gitBusy = false
		up.gitErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

// --- Worktrees & Multi-Agent Arena ---

func (cs *controllerSession) requestAgentWorktrees() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := "wtl-" + protocol.NewID()[:8]
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.mu.Unlock()
		return
	}
	as.ensureCockpitLocked().ensureUpgradeLocked().worktreeReqID = reqID
	as.mu.Unlock()
	_ = cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorktreeList,
		RequestID: reqID,
		Cwd:       cwd,
	})
}

func (cs *controllerSession) launchAgentArena() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := as.currentCwd
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	prompt := strings.TrimSpace(up.arenaPrompt)
	if prompt == "" {
		prompt = strings.TrimSpace(as.draft)
	}
	var ids []string
	for _, ag := range as.agents {
		if agentDescriptorSelectable(ag) && up.arenaSelected[ag.ID] {
			ids = append(ids, ag.ID)
		}
	}
	if len(ids) < 2 || prompt == "" {
		up.arenaErr = tr("Select at least 2 available AI Agents and enter a prompt.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	up.arenaBusy = true
	up.arenaErr = ""
	mode := as.selectedMode
	policy := as.ensureCockpitLocked().approvalPolicy
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgArenaRun,
		RequestID:      "ar-" + protocol.NewID()[:8],
		Cwd:            cwd,
		Prompt:         prompt,
		AgentIDs:       ids,
		Mode:           mode,
		ApprovalPolicy: policy,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.arenaBusy = false
		up.arenaErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) applyOrRemoveWorktree(wtPath string, apply bool) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(wtPath) == "" {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.mu.Unlock()
		return
	}
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	reqID := "wta-" + protocol.NewID()[:8]
	up.worktreeReqID = reqID
	up.arenaBusy = true
	up.arenaErr = ""
	as.mu.Unlock()
	msgType := protocol.AgentMsgWorktreeRemove
	if apply {
		msgType = protocol.AgentMsgWorktreeApply
	}
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:         msgType,
		RequestID:    reqID,
		Cwd:          cwd,
		WorktreePath: wtPath,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.arenaBusy = false
		up.arenaErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

// --- Workspace Context Inspector & Session Meta / Export ---

func (cs *controllerSession) requestAgentWorkspaceContext() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.mu.Unlock()
		return
	}
	agentID := as.selectedAgentID
	reqID := "ctx-" + protocol.NewID()[:8]
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	up.contextReqID = reqID
	up.contextLoading = true
	up.contextErr = ""
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorkspaceContext,
		RequestID: reqID,
		Cwd:       cwd,
		AgentID:   agentID,
	}); err != nil {
		as.mu.Lock()
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.contextLoading = false
		up.contextErr = err.Error()
		as.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) sendSessionMetaUpdate(agentID, convID string, pin, del *bool, title string) {
	_ = cs.sendAgentMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgSessionMetaUpdate,
		RequestID:      "meta-" + protocol.NewID()[:8],
		AgentID:        agentID,
		ConversationID: convID,
		Pinned:         pin,
		Deleted:        del,
		Title:          title,
	})
}

func (cs *controllerSession) exportAgentTranscriptMarkdown() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	_, agentName := as.currentAgentIdentityLocked()
	cwd := as.currentCwd
	msgs := make([]protocol.AgentHistoryMessage, 0, len(as.messages))
	for _, m := range as.messages {
		var tools []protocol.AgentHistoryToolItem
		for _, t := range m.tools {
			tools = append(tools, protocol.AgentHistoryToolItem{
				Name: t.name, Summary: t.summary, Output: t.output, Status: t.status,
			})
		}
		msgs = append(msgs, protocol.AgentHistoryMessage{
			Role:     m.role,
			Text:     m.text,
			Thinking: m.thinking,
			Model:    m.model,
			Tools:    tools,
		})
	}
	as.mu.Unlock()
	md := agentcli.FormatTranscriptMarkdown(fmt.Sprintf("%s · %s", cs.targetName, agentName), agentName, cwd, msgs)
	if err := clipboard.New().Write(clipboard.KindText, []byte(md)); err == nil {
		cs.showSessionToast(tr("Transcript exported to clipboard (Markdown)"), badgeSuccess)
	} else {
		cs.showSessionToast(tr("Failed to copy transcript"), badgeDanger)
	}
}

func (cs *controllerSession) buildAgentUpgradeSnapshotLocked(as *sessionAgentState) uibridge.AgentUpgradeState {
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	selCopy := make(map[string]bool, len(up.arenaSelected))
	for k, v := range up.arenaSelected {
		selCopy[k] = v
	}
	queueLabels := make([]string, 0, len(up.queue))
	for _, item := range up.queue {
		queueLabels = append(queueLabels, formatQueuedPromptSummary(item))
	}
	return uibridge.AgentUpgradeState{
		Queue:              queueLabels,
		SteerPending:       up.steerPending != nil,
		ManageOpen:         up.manageOpen,
		CanManageAgents:    up.canManageAgents,
		AllowExternalGuest: up.allowExternalGuest,
		ManageBusy:         up.manageBusy,
		ManageStatus:       up.manageStatus,
		ManageError:        up.manageErr,
		ManageAddOpen:      up.manageAddOpen,
		ManageDraftName:    up.manageDraftName,
		ManageDraftBinary:  up.manageDraftBinary,
		ManageDraftMode:    up.manageDraftMode,
		ManageDraftArgs:    up.manageDraftArgs,
		ManageShowUnavail:  up.manageShowUnavail,
		GitStatus:          up.gitStatus,
		GitBusy:            up.gitBusy,
		GitStatusMsg:       up.gitStatusMsg,
		GitError:           up.gitErr,
		CommitDraft:        up.commitDraft,
		BranchDraft:        up.branchDraft,
		CreateBranch:       up.createBranch,
		UseWorktree:        up.useWorktree,
		ArenaOpen:          up.arenaOpen,
		ArenaSelected:      selCopy,
		ArenaPrompt:        up.arenaPrompt,
		ArenaBusy:          up.arenaBusy,
		ArenaStatus:        up.arenaStatus,
		ArenaError:         up.arenaErr,
		ArenaEntries:       append([]protocol.AgentArenaEntry(nil), up.arenaEntries...),
		Worktrees:          append([]protocol.AgentWorktreeInfo(nil), up.worktrees...),
		ContextOpen:        up.contextOpen,
		ContextLoading:     up.contextLoading,
		ContextError:       up.contextErr,
		Context:            up.context,
	}
}

func (a *app) buildAgentUpgradeActions(cs *controllerSession) uibridge.AgentUpgradeActions {
	withUp := func(fn func(*agentUpgradeState)) {
		as := cs.ensureAgentState()
		if as == nil {
			return
		}
		as.mu.Lock()
		fn(as.ensureCockpitLocked().ensureUpgradeLocked())
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
	return uibridge.AgentUpgradeActions{
		EnqueuePrompt: func(t string) { cs.enqueueAgentPrompt(t) },
		RemoveQueued:  func(i int) { cs.removeQueuedAgentPrompt(i) },
		ClearQueue:    func() { cs.clearQueuedAgentPrompts() },
		SteerPrompt:   func(t string) { cs.steerAgentPrompt(t) },
		OpenManager: func() {
			withUp(func(u *agentUpgradeState) { u.manageOpen = true; u.manageErr = ""; u.manageStatus = "" })
		},
		CloseManager: func() {
			withUp(func(u *agentUpgradeState) { u.manageOpen = false; u.manageAddOpen = false })
		},
		ToggleShowUnavail: func() {
			withUp(func(u *agentUpgradeState) { u.manageShowUnavail = !u.manageShowUnavail })
		},
		RemoteToggleAgent: func(id string, on bool) {
			en := on
			cs.sendAgentManage(protocol.AgentManageToggleAgent, &protocol.AgentManagePayload{AgentID: id, Enabled: &en})
		},
		RemoteSetExternalGuest: func(on bool) {
			en := on
			cs.sendAgentManage(protocol.AgentManageSetPolicy, &protocol.AgentManagePayload{AllowExternalGuest: &en})
		},
		RemoteRedetect:        func() { cs.sendAgentManage(protocol.AgentManageRedetect, nil) },
		SetManageAddOpen:      func(o bool) { withUp(func(u *agentUpgradeState) { u.manageAddOpen = o; u.manageErr = "" }) },
		SetManageDraftName:    func(v string) { withUp(func(u *agentUpgradeState) { u.manageDraftName = v }) },
		SetManageDraftBinary:  func(v string) { withUp(func(u *agentUpgradeState) { u.manageDraftBinary = v }) },
		SetManageDraftMode:    func(m int) { withUp(func(u *agentUpgradeState) { u.manageDraftMode = m }) },
		SetManageDraftArgs:    func(v string) { withUp(func(u *agentUpgradeState) { u.manageDraftArgs = v }) },
		SubmitManageAddCustom: func() { cs.submitManageAddCustom() },
		RemoteRemoveCustom: func(id string) {
			cs.sendAgentManage(protocol.AgentManageRemoveCustom, &protocol.AgentManagePayload{AgentID: id})
		},
		RefreshGitStatus: func() { cs.requestAgentGitStatus() },
		StageGitFile:     func(p string, st bool) { cs.stageAgentGitFile(p, st) },
		SetCommitDraft:   func(v string) { withUp(func(u *agentUpgradeState) { u.commitDraft = v }) },
		SubmitGitCommit:  func() { cs.submitAgentGitCommit() },
		SetBranchDraft:   func(v string) { withUp(func(u *agentUpgradeState) { u.branchDraft = v }) },
		SetCreateBranch:  func(cr bool) { withUp(func(u *agentUpgradeState) { u.createBranch = cr }) },
		SubmitGitCheckout: func(b string, cr bool) { cs.submitAgentGitCheckout(b, cr) },
		ToggleUseWorktree: func(on bool) { withUp(func(u *agentUpgradeState) { u.useWorktree = on }) },
		OpenArena: func() {
			withUp(func(u *agentUpgradeState) {
				u.arenaOpen = true
				u.arenaErr = ""
				if len(u.arenaSelected) == 0 && cs.agent != nil {
					cnt := 0
					for _, ag := range cs.agent.agents {
						if agentDescriptorSelectable(ag) && cnt < 2 {
							u.arenaSelected[ag.ID] = true
							cnt++
						}
					}
				}
			})
			cs.requestAgentWorktrees()
		},
		CloseArena:       func() { withUp(func(u *agentUpgradeState) { u.arenaOpen = false }) },
		ToggleArenaAgent: func(id string) { withUp(func(u *agentUpgradeState) { u.arenaSelected[id] = !u.arenaSelected[id] }) },
		SetArenaPrompt:   func(v string) { withUp(func(u *agentUpgradeState) { u.arenaPrompt = v }) },
		LaunchArena:      func() { cs.launchAgentArena() },
		RefreshWorktrees: func() { cs.requestAgentWorktrees() },
		ApplyWorktree:    func(p string) { cs.applyOrRemoveWorktree(p, true) },
		RemoveWorktree:   func(p string) { cs.applyOrRemoveWorktree(p, false) },
		OpenContext: func() {
			withUp(func(u *agentUpgradeState) { u.contextOpen = true })
			cs.requestAgentWorkspaceContext()
		},
		CloseContext:   func() { withUp(func(u *agentUpgradeState) { u.contextOpen = false }) },
		RefreshContext: func() { cs.requestAgentWorkspaceContext() },
		TogglePinSession: func(aid, cid string, nextPin bool) {
			p := nextPin
			cs.sendSessionMetaUpdate(aid, cid, &p, nil, "")
		},
		DeleteSession: func(aid, cid string) {
			cs.confirmOrDeleteAgentSession(aid, cid)
		},
		ExportMarkdown: func() { cs.exportAgentTranscriptMarkdown() },
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
