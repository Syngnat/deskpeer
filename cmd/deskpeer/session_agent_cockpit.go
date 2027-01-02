package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

type agentArtifactDownload struct {
	state      uibridge.AgentArtifactState
	attachment *protocol.AgentAttachment
	buf        []byte
	saveOnDone bool
}

type agentCockpitState struct {
	approvalPolicy        string
	approvalPolicyUserSet bool
	supportsSnapshot      bool
	supportsTasks         bool
	snapshotLoading       bool
	snapshotReqID         string
	latestSnapshot        *uibridge.AgentArtifactState
	previewArtifactID     string
	artifactsByID         map[string]*agentArtifactDownload
	saveArtifactFn        func(name string, data []byte)

	diffOpen          bool
	diffLoading       bool
	diffErr           string
	diffReqID         string
	diffExpandedFiles map[string]bool
	diff              *protocol.AgentGitDiff

	filePreviewOpen         bool
	filePreviewLoading      bool
	filePreviewErr          string
	filePreviewReqID        string
	filePreviewPath         string
	filePreviewLine         int
	filePreviewResolveReqID string
	filePreviewResolvedOnce bool
	filePreview             *protocol.AgentFilePreview

	atMenuOpen   bool
	atQuery      string
	atLoading    bool
	atReqID      string
	atMatches    []protocol.AgentFileMatch
	atLastSentAt time.Time

	slashMenuOpen bool
	activeMenuIdx int

	confirmKey   string
	confirmUntil time.Time
	confirmNowFn func() time.Time
	confirmTimer *time.Timer

	tasksOpen    bool
	tasksLoading bool
	activeTaskID string
	taskSeqs     map[string]int64
	tasks        []protocol.AgentTaskSummary

	handoffOpen bool
	handoffNote string

	reviewOpen    bool
	reviewLoading bool
	reviewErr     string
	reviewReqID   string
	review        *protocol.AgentReviewResult
	reviewChecked map[string]bool

	hostPickerOpen      bool
	hostPickerLoading   bool
	hostPickerErr       string
	hostPickerReqID     string
	hostAttachReqID     string
	hostPickerPath      string
	hostPickerLastCwd   string
	hostPickerParent    string
	hostPickerQuery     string
	hostPickerTruncated bool
	hostPickerRoots     []protocol.AgentHostRoot
	hostPickerEntries   []protocol.AgentHostEntry
	upgrade             *agentUpgradeState
}

func newAgentCockpitState() *agentCockpitState {
	return &agentCockpitState{
		approvalPolicy:    protocol.AgentApprovalPolicyBalanced,
		artifactsByID:     make(map[string]*agentArtifactDownload),
		diffExpandedFiles: make(map[string]bool),
		taskSeqs:          make(map[string]int64),
		reviewChecked:     make(map[string]bool),
	}
}

const destructiveConfirmTTL = 3 * time.Second

func (ck *agentCockpitState) nowLocked() time.Time {
	if ck != nil && ck.confirmNowFn != nil {
		return ck.confirmNowFn()
	}
	return time.Now()
}

func (ck *agentCockpitState) activeConfirmKeyLocked() string {
	if ck == nil || ck.confirmKey == "" {
		return ""
	}
	if !ck.nowLocked().Before(ck.confirmUntil) {
		ck.confirmKey = ""
		ck.confirmUntil = time.Time{}
		return ""
	}
	return ck.confirmKey
}

func (ck *agentCockpitState) clearConfirmLocked() {
	if ck == nil {
		return
	}
	ck.confirmKey = ""
	ck.confirmUntil = time.Time{}
	if ck.confirmTimer != nil {
		ck.confirmTimer.Stop()
		ck.confirmTimer = nil
	}
}

func (ck *agentCockpitState) armOrConfirmLocked(key string) bool {
	if ck == nil || strings.TrimSpace(key) == "" {
		return false
	}
	now := ck.nowLocked()
	if ck.confirmKey == key && now.Before(ck.confirmUntil) {
		ck.clearConfirmLocked()
		return true
	}
	if ck.confirmTimer != nil {
		ck.confirmTimer.Stop()
		ck.confirmTimer = nil
	}
	ck.confirmKey = key
	ck.confirmUntil = now.Add(destructiveConfirmTTL)
	return false
}

func (as *sessionAgentState) ensureCockpitLocked() *agentCockpitState {
	if as.cockpit == nil {
		as.cockpit = newAgentCockpitState()
	}
	return as.cockpit
}

func (as *sessionAgentState) effectiveTargetCwdLocked() string {
	if as == nil {
		return ""
	}
	if wt := strings.TrimSpace(as.activeWorktreePath); wt != "" {
		return wt
	}
	return strings.TrimSpace(as.currentCwd)
}

func (as *sessionAgentState) resetWorkspaceScopedCockpitLocked() (refreshDiff, refreshGitStatus, refreshWorktrees, refreshContext bool) {
	if as == nil {
		return false, false, false, false
	}
	as.activeWorktreePath = ""
	as.activeWorktreeBranch = ""
	ck := as.ensureCockpitLocked()
	staleReqID := "stale-" + protocol.NewID()[:8]

	ck.diff = nil
	ck.diffLoading = false
	ck.diffErr = ""
	ck.diffReqID = staleReqID
	ck.diffExpandedFiles = make(map[string]bool)
	ck.clearConfirmLocked()

	ck.filePreviewOpen = false
	ck.filePreviewLoading = false
	ck.filePreviewErr = ""
	ck.filePreviewReqID = staleReqID
	ck.filePreviewPath = ""
	ck.filePreviewLine = 0
	ck.filePreviewResolveReqID = ""
	ck.filePreviewResolvedOnce = false
	ck.filePreview = nil

	ck.atMenuOpen = false
	ck.atQuery = ""
	ck.atLoading = false
	ck.atReqID = staleReqID
	ck.atMatches = nil
	ck.activeMenuIdx = 0

	ck.review = nil
	ck.reviewLoading = false
	ck.reviewErr = ""
	ck.reviewReqID = staleReqID
	ck.reviewChecked = make(map[string]bool)

	up := ck.ensureUpgradeLocked()
	up.gitStatus = nil
	up.gitBusy = false
	up.gitStatusMsg = ""
	up.gitErr = ""
	up.commitDraft = ""
	up.branchDraft = ""
	up.createBranch = false
	up.gitReqID = staleReqID

	up.worktrees = nil
	up.arenaEntries = nil
	up.arenaBusy = false
	up.arenaStatus = ""
	up.arenaErr = ""
	up.worktreeReqID = staleReqID

	up.context = nil
	up.contextLoading = false
	up.contextErr = ""
	up.contextReqID = staleReqID

	hasCwd := strings.TrimSpace(as.currentCwd) != ""
	refreshDiff = hasCwd && (ck.diffOpen || uibridge.IsOverviewSectionExpanded(as.overviewExpanded, uibridge.OverviewSectionReview))
	refreshGitStatus = hasCwd && ck.diffOpen
	refreshWorktrees = hasCwd && up.arenaOpen
	refreshContext = hasCwd && up.contextOpen
	return refreshDiff, refreshGitStatus, refreshWorktrees, refreshContext
}

func (cs *controllerSession) refreshOpenWorkspaceCockpit(refreshDiff, refreshGitStatus, refreshWorktrees, refreshContext bool) {
	if cs == nil {
		return
	}
	if refreshDiff {
		cs.requestAgentDiff()
	}
	if refreshGitStatus {
		cs.requestAgentGitStatus()
	}
	if refreshWorktrees {
		cs.requestAgentWorktrees()
	}
	if refreshContext {
		cs.requestAgentWorkspaceContext()
	}
}

func (cs *controllerSession) handleAgentCockpitCatalogLocked(cat *protocol.AgentCatalog) {
	if cs == nil || cs.agent == nil || cat == nil {
		return
	}
	ck := cs.agent.ensureCockpitLocked()
	if !ck.approvalPolicyUserSet && strings.TrimSpace(cat.DefaultApprovalPolicy) != "" {
		ck.approvalPolicy = protocol.NormalizeAgentApprovalPolicy(cat.DefaultApprovalPolicy)
	} else if ck.approvalPolicy == "" {
		ck.approvalPolicy = protocol.AgentApprovalPolicyBalanced
	}
	ck.supportsSnapshot = cat.SupportsSnapshot
	ck.supportsTasks = cat.SupportsTasks
	if len(cat.ActiveTasks) > 0 {
		ck.tasks = append([]protocol.AgentTaskSummary(nil), cat.ActiveTasks...)
	}
	cs.handleAgentUpgradeCatalogLocked(cat)
	cs.handleAgentCrewCatalogLocked(cat)
}

func (cs *controllerSession) handleAgentCockpitMessage(msg protocol.AgentMessage) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	switch msg.Type {
	case protocol.AgentMsgGitDiffResult:
		cs.handleGitDiffResult(msg)
	case protocol.AgentMsgGitRevertResult:
		cs.handleGitRevertResult(msg)
	case protocol.AgentMsgFilePreview:
		cs.handleFilePreviewResult(msg)
	case protocol.AgentMsgSearchFilesResult:
		cs.handleSearchFilesResult(msg)
	case protocol.AgentMsgArtifactMeta:
		cs.handleArtifactMeta(msg)
	case protocol.AgentMsgArtifactChunk:
		cs.handleArtifactChunk(msg)
	case protocol.AgentMsgArtifactDone:
		cs.handleArtifactDone(msg)
	case protocol.AgentMsgRollbackResult:
		cs.handleRollbackResult(msg)
	case protocol.AgentMsgTaskListResult:
		cs.handleTaskListResult(msg)
	case protocol.AgentMsgTaskSubscribed:
		cs.handleTaskSubscribed(msg)
	case protocol.AgentMsgTaskUpdate:
		cs.handleTaskUpdate(msg)
	case protocol.AgentMsgHandoffResult:
		cs.handleHandoffResult(msg)
	case protocol.AgentMsgReviewResult:
		cs.handleReviewResult(msg)
	case protocol.AgentMsgHostBrowseResult:
		cs.handleHostBrowseResult(msg)
	case protocol.AgentMsgCrewSnapshot, protocol.AgentMsgCrewListResult:
		return cs.handleAgentCrewMessage(msg)
	default:
		return cs.handleAgentUpgradeMessage(msg)
	}
	return true
}

func (cs *controllerSession) handleGitDiffResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if msg.RequestID != "" && ck.diffReqID != "" && msg.RequestID != ck.diffReqID {
		as.mu.Unlock()
		return
	}
	ck.diffLoading = false
	ck.diffErr = ""
	ck.diff = msg.GitDiff
	ck.diffExpandedFiles = make(map[string]bool)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleGitRevertResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if !msg.OK {
		ck.diffErr = nonEmptyString(msg.Message, nonEmptyString(msg.Error, tr("Failed to revert file.")))
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	as.mu.Unlock()
	cs.showSessionToast(trf("Reverted %s", msg.Path), badgeSuccess)
	cs.requestAgentDiff()
}

func (cs *controllerSession) handleFilePreviewResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if msg.RequestID != "" && ck.filePreviewReqID != "" && msg.RequestID != ck.filePreviewReqID {
		as.mu.Unlock()
		return
	}
	ck.filePreviewLoading = false
	ck.filePreviewErr = ""
	ck.filePreview = msg.FilePreview
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleSearchFilesResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	var retryRead *protocol.AgentMessage
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if msg.RequestID != "" && ck.filePreviewResolveReqID != "" && msg.RequestID == ck.filePreviewResolveReqID {
		ck.filePreviewResolveReqID = ""
		target := strings.TrimSpace(ck.filePreviewPath)
		resolved := pickExactBasenameFileMatch(msg.Files, target)
		if resolved != "" {
			reqID := protocol.NewID()
			startLine := 1
			if ck.filePreviewLine > 20 {
				startLine = ck.filePreviewLine - 20
			}
			ck.filePreviewReqID = reqID
			ck.filePreviewPath = resolved
			ck.filePreviewLoading = true
			ck.filePreviewErr = ""
			ck.filePreview = &protocol.AgentFilePreview{Path: resolved}
			cwd := as.effectiveTargetCwdLocked()
			retryRead = &protocol.AgentMessage{
				Type:      protocol.AgentMsgReadFile,
				RequestID: reqID,
				Cwd:       cwd,
				Path:      resolved,
				StartLine: startLine,
				MaxLines:  200,
			}
		} else {
			ck.filePreviewLoading = false
			ck.filePreviewErr = tr("File not found in workspace.")
		}
		as.mu.Unlock()
		if retryRead != nil {
			if err := cs.sendAgentMsg(*retryRead); err != nil {
				as.mu.Lock()
				ck2 := as.ensureCockpitLocked()
				ck2.filePreviewLoading = false
				ck2.filePreviewErr = err.Error()
				as.mu.Unlock()
			}
		}
		cs.updateSessionUI(func() {})
		return
	}
	if msg.RequestID != "" && ck.atReqID != "" && msg.RequestID != ck.atReqID {
		as.mu.Unlock()
		return
	}
	ck.atLoading = false
	ck.atMatches = append([]protocol.AgentFileMatch(nil), msg.Files...)
	if len(ck.atMatches) == 0 {
		ck.activeMenuIdx = 0
	} else if ck.activeMenuIdx >= len(ck.atMatches) {
		ck.activeMenuIdx = len(ck.atMatches) - 1
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func pickExactBasenameFileMatch(files []protocol.AgentFileMatch, target string) string {
	want := strings.TrimSpace(target)
	if want == "" {
		return ""
	}
	best := ""
	for _, f := range files {
		p := strings.TrimSpace(f.Path)
		if p == "" {
			continue
		}
		base := uibridge.ShortPathLabel(p)
		if strings.EqualFold(base, want) {
			if best == "" || len(p) < len(best) {
				best = p
			}
		}
	}
	return best
}

func (cs *controllerSession) handleArtifactMeta(msg protocol.AgentMessage) {
	if msg.Artifact == nil {
		return
	}
	as := cs.ensureAgentState()
	art := *msg.Artifact
	artID := strings.TrimSpace(msg.ArtifactID)
	if artID == "" {
		artID = strings.TrimSpace(art.ID)
	}
	if artID == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	state := uibridge.AgentArtifactState{
		ID:           artID,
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
		Loading:      true,
	}
	if msg.Attachment != nil && state.AttachmentID == "" {
		state.AttachmentID = msg.Attachment.ID
	}
	prevSaveOnDone := false
	if prev, ok := ck.artifactsByID[artID]; ok && prev != nil {
		prevSaveOnDone = prev.saveOnDone
	}
	dl := &agentArtifactDownload{
		state:      state,
		attachment: msg.Attachment,
		saveOnDone: prevSaveOnDone,
	}
	if art.Size > 0 && art.Size <= protocol.AgentMaxArtifactBytes {
		dl.buf = make([]byte, 0, art.Size)
	}
	ck.artifactsByID[artID] = dl
	if art.Kind == "snapshot" || (ck.snapshotReqID != "" && ck.snapshotReqID == msg.RequestID) {
		ck.snapshotLoading = false
		cp := state
		ck.latestSnapshot = &cp
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleArtifactChunk(msg protocol.AgentMessage) {
	artID := strings.TrimSpace(msg.ArtifactID)
	if artID == "" {
		return
	}
	chunk, err := protocol.DecodeAgentArtifactData(msg.Data)
	if err != nil {
		return
	}
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	dl, ok := ck.artifactsByID[artID]
	if !ok {
		as.mu.Unlock()
		return
	}
	if int64(len(dl.buf)+len(chunk)) > protocol.AgentMaxArtifactBytes {
		dl.state.Loading = false
		dl.state.ErrorText = tr("Artifact exceeds maximum size.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	dl.buf = append(dl.buf, chunk...)
	if dl.state.Size > 0 {
		dl.state.Progress = float32(len(dl.buf)) / float32(dl.state.Size)
	}
	if ck.latestSnapshot != nil && ck.latestSnapshot.ID == artID {
		cp := dl.state
		ck.latestSnapshot = &cp
	}
	as.mu.Unlock()
	cs.scheduleAgentUIRefresh()
}

func (cs *controllerSession) handleArtifactDone(msg protocol.AgentMessage) {
	artID := strings.TrimSpace(msg.ArtifactID)
	if artID == "" {
		return
	}
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	dl, ok := ck.artifactsByID[artID]
	if !ok {
		as.mu.Unlock()
		return
	}
	dl.state.Loading = false
	dl.state.Progress = 1
	expectedHash := strings.TrimSpace(msg.Sha256)
	if expectedHash == "" {
		expectedHash = strings.TrimSpace(dl.state.Sha256)
	}
	if expectedHash != "" && len(dl.buf) > 0 {
		sum := sha256.Sum256(dl.buf)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), expectedHash) {
			dl.state.ErrorText = tr("Artifact checksum verification failed.")
		}
	}
	if dl.state.ErrorText == "" {
		dl.state.Data = append([]byte(nil), dl.buf...)
		if msg.Size > 0 {
			dl.state.Size = msg.Size
		}
	}
	if ck.latestSnapshot != nil && ck.latestSnapshot.ID == artID {
		cp := dl.state
		ck.latestSnapshot = &cp
	}
	var saveName string
	var saveData []byte
	if dl.saveOnDone && dl.state.ErrorText == "" && len(dl.state.Data) > 0 {
		dl.saveOnDone = false
		saveName = nonEmptyString(dl.state.Name, "artifact.bin")
		saveData = append([]byte(nil), dl.state.Data...)
	}
	as.mu.Unlock()
	if len(saveData) > 0 {
		cs.promptSaveArtifactBytes(saveName, saveData)
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleRollbackResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	if !msg.OK {
		cs.setAgentErrText(nonEmptyString(msg.Message, nonEmptyString(msg.Error, tr("Checkpoint rollback failed."))))
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m.checkpointID == msg.CheckpointID {
			m.checkpointID = ""
		}
	}
	ck := as.ensureCockpitLocked()
	diffOpen := ck.diffOpen
	as.mu.Unlock()
	cs.showSessionToast(trf("Rolled back %d files", len(msg.RestoredFiles)+len(msg.RemovedFiles)), badgeSuccess)
	if diffOpen {
		cs.requestAgentDiff()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleTaskListResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.tasksLoading = false
	prevActiveByID := make(map[string]bool, len(ck.tasks))
	for _, old := range ck.tasks {
		if isActiveAgentTaskStatus(old.Status) {
			prevActiveByID[old.TaskID] = true
		}
	}
	for _, incoming := range msg.Tasks {
		if !isNonWorkerAgentTask(incoming) {
			continue
		}
		wasActive := prevActiveByID[incoming.TaskID]
		if !wasActive {
			if bg := as.findBackgroundRunLocked(incoming.RunID, incoming.TaskID); bg != nil && !bg.finished {
				wasActive = true
			}
		}
		if wasActive && !isActiveAgentTaskStatus(incoming.Status) &&
			!strings.EqualFold(strings.TrimSpace(incoming.Status), protocol.AgentTaskStatusCancelled) {
			as.markConversationUnreadDoneLocked(incoming.ConversationID)
		}
	}
	ck.tasks = append([]protocol.AgentTaskSummary(nil), msg.Tasks...)
	as.syncActiveConversationsIntoRecentSessionsLocked()
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleTaskSubscribed(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	var refreshDiff, refreshGit, refreshWT, refreshCtx bool
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	prevTaskID := strings.TrimSpace(ck.activeTaskID)
	prevConvID := strings.TrimSpace(as.conversationID)
	prevCwd := strings.TrimSpace(as.currentCwd)
	targetTaskID := strings.TrimSpace(msg.TaskID)
	var targetRunID, nextConvID, nextCwd string
	if msg.Task != nil {
		if strings.TrimSpace(msg.Task.TaskID) != "" {
			targetTaskID = strings.TrimSpace(msg.Task.TaskID)
		}
		targetRunID = strings.TrimSpace(msg.Task.RunID)
		nextConvID = strings.TrimSpace(msg.Task.ConversationID)
		nextCwd = strings.TrimSpace(msg.Task.Cwd)
	}
	sameTask := prevTaskID != "" && targetTaskID != "" && prevTaskID == targetTaskID
	sameConv := prevConvID != "" && nextConvID != "" && prevConvID == nextConvID
	hasTargetMsg := (targetRunID != "" && as.findMessageByRunLocked(targetRunID) != nil) ||
		(targetTaskID != "" && as.findMessageByRunLocked(targetTaskID) != nil)
	if msg.Task != nil &&
		(as.isRunDiscardedLocked(targetRunID) || as.isRunDiscardedLocked(targetTaskID)) &&
		prevTaskID != targetTaskID &&
		(nextConvID == "" || prevConvID != nextConvID) {
		upsertTaskLocked(ck, *msg.Task)
		as.upsertRecentSessionFromTaskLocked(*msg.Task)
		if msg.LastSeq > 0 && targetTaskID != "" {
			ck.taskSeqs[targetTaskID] = msg.LastSeq
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	if as.activeRunID != "" && as.activeRunID != targetRunID && as.activeRunID != targetTaskID {
		as.detachActiveRunForNavigationLocked()
	}
	if sameConv && !hasTargetMsg && len(as.messages) > 0 {
		last := as.messages[len(as.messages)-1]
		if last != nil && last.runID == "" && last.role == "assistant" && (last.id == "hist-live" || last.streaming) {
			as.messages = as.messages[:len(as.messages)-1]
		}
	}
	as.settleExternalLiveHistoryLocked()
	keepExisting := sameConv || hasTargetMsg || (sameTask && prevConvID == "" && nextConvID == "")
	if !keepExisting {
		as.discardVisibleRunsLocked()
		as.messages = nil
		as.historyLoadReqID = ""
		as.historyLoading = false
		as.historyHasMore = false
		as.clearQueueAndSteerLocked()
		as.activeWorktreePath = ""
		as.activeWorktreeBranch = ""
	}
	if nextCwd != "" && nextCwd != prevCwd {
		as.currentCwd = nextCwd
		as.browseDir = nextCwd
		as.dirEntries = nil
		refreshDiff, refreshGit, refreshWT, refreshCtx = as.resetWorkspaceScopedCockpitLocked()
	}
	delete(as.discardedRuns, targetTaskID)
	if targetTaskID != "" {
		ck.activeTaskID = targetTaskID
	}
	if msg.Task != nil {
		effRunID := nonEmptyString(targetRunID, strings.TrimSpace(msg.Task.TaskID))
		delete(as.discardedRuns, strings.TrimSpace(msg.Task.TaskID))
		delete(as.discardedRuns, targetRunID)
		upsertTaskLocked(ck, *msg.Task)
		as.upsertRecentSessionFromTaskLocked(*msg.Task)
		ck.activeTaskID = msg.Task.TaskID
		if msg.Task.Cwd != "" {
			as.currentCwd = msg.Task.Cwd
		}
		if msg.Task.AgentID != "" {
			as.selectedAgentID = msg.Task.AgentID
		}
		if msg.Task.ConversationID != "" {
			as.conversationID = msg.Task.ConversationID
			as.clearConversationUnreadDoneLocked(msg.Task.ConversationID)
		} else if !sameTask && !sameConv && !hasTargetMsg {
			as.conversationID = ""
		}
		cs.reconcileSubscribedTaskBubblesLocked(as, *msg.Task)
		if effRunID != "" && isActiveAgentTaskStatus(msg.Task.Status) {
			as.activeRunID = effRunID
			as.statusBanner = ""
			cs.startAgentElapsedTickerLocked(as)
		} else {
			as.activeRunID = ""
			as.stopElapsedTickerLocked()
		}
		if msg.Task.PendingApproval != nil {
			m := as.ensureAssistantMessageLocked(effRunID)
			upsertMessageApprovalLocked(m, approvalStateFromProtocol(msg.Task.TaskID, effRunID, msg.Task.PendingApproval))
		}
		if msg.Task.PendingQuestion != nil {
			m := as.ensureAssistantMessageLocked(effRunID)
			upsertMessageQuestionLocked(m, questionStateFromProtocol(msg.Task.TaskID, effRunID, msg.Task.PendingQuestion))
		}
	}
	if msg.LastSeq > 0 && msg.TaskID != "" {
		ck.taskSeqs[msg.TaskID] = msg.LastSeq
	}
	as.mu.Unlock()
	cs.refreshOpenWorkspaceCockpit(refreshDiff, refreshGit, refreshWT, refreshCtx)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleTaskUpdate(msg protocol.AgentMessage) {
	if msg.Task == nil {
		return
	}
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	t := *msg.Task
	if isNonWorkerAgentTask(t) && !isActiveAgentTaskStatus(t.Status) &&
		!strings.EqualFold(strings.TrimSpace(t.Status), protocol.AgentTaskStatusCancelled) {
		wasActive := false
		for _, old := range ck.tasks {
			if old.TaskID == t.TaskID && isActiveAgentTaskStatus(old.Status) {
				wasActive = true
				break
			}
		}
		if !wasActive {
			if bg := as.findBackgroundRunLocked(t.RunID, t.TaskID); bg != nil && !bg.finished {
				wasActive = true
			}
		}
		if wasActive {
			cid := strings.TrimSpace(t.ConversationID)
			if cid == "" {
				if bg := as.findBackgroundRunLocked(t.RunID, t.TaskID); bg != nil {
					cid = strings.TrimSpace(bg.conversationID)
				}
			}
			as.markConversationUnreadDoneLocked(cid)
		}
	}
	upsertTaskLocked(ck, t)
	as.upsertRecentSessionFromTaskLocked(t)
	if cid := strings.TrimSpace(t.ConversationID); cid != "" &&
		as.conversationID == "" &&
		as.activeRunID != "" &&
		(t.RunID == as.activeRunID || t.TaskID == ck.activeTaskID) {
		as.conversationID = cid
		as.clearConversationUnreadDoneLocked(cid)
	}
	if t.LastSeq > 0 {
		ck.taskSeqs[t.TaskID] = t.LastSeq
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleHandoffResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.handoffOpen = false
	ck.handoffNote = ""
	if msg.Task != nil {
		upsertTaskLocked(ck, *msg.Task)
		ck.activeTaskID = msg.Task.TaskID
	} else if msg.TaskID != "" {
		ck.activeTaskID = msg.TaskID
	}
	if msg.AgentID != "" {
		as.selectedAgentID = msg.AgentID
	}
	if msg.Cwd != "" {
		as.currentCwd = msg.Cwd
	}
	runID := strings.TrimSpace(msg.RunID)
	if runID == "" {
		runID = strings.TrimSpace(msg.TaskID)
	}
	if runID != "" {
		handoffPrompt := nonEmptyString(strings.TrimSpace(msg.Prompt), tr("Handoff task started"))
		agentID, agentName := as.currentAgentIdentityLocked()
		startedAt := time.Now()
		as.settleExternalLiveHistoryLocked()
		as.activeRunID = runID
		as.rememberRunMetadataLocked(runID, nonEmptyString(ck.activeTaskID, runID), agentID, agentName, as.currentCwd, as.conversationID, handoffPrompt, nil, startedAt)
		as.msgSeq++
		as.messages = append(as.messages, &agentChatMessage{
			id:    fmt.Sprintf("u-%d", as.msgSeq),
			runID: runID,
			role:  "user",
			text:  handoffPrompt,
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
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleReviewResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if msg.RequestID != "" && ck.reviewReqID != "" && msg.RequestID != ck.reviewReqID {
		as.mu.Unlock()
		return
	}
	ck.reviewLoading = false
	ck.reviewErr = ""
	ck.review = msg.Review
	ck.reviewChecked = make(map[string]bool)
	if msg.Review != nil {
		for _, f := range msg.Review.Findings {
			sev := strings.ToLower(strings.TrimSpace(f.Severity))
			if sev == protocol.AgentReviewSeverityCritical || sev == protocol.AgentReviewSeverityHigh {
				ck.reviewChecked[f.ID] = true
			}
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func upsertTaskLocked(ck *agentCockpitState, item protocol.AgentTaskSummary) {
	if ck == nil || strings.TrimSpace(item.TaskID) == "" {
		return
	}
	for i := range ck.tasks {
		if ck.tasks[i].TaskID == item.TaskID {
			ck.tasks[i] = item
			return
		}
	}
	ck.tasks = append([]protocol.AgentTaskSummary{item}, ck.tasks...)
}

func (cs *controllerSession) handleAgentCockpitErrorLocked(msg protocol.AgentMessage) (bool, *protocol.AgentMessage) {
	as := cs.agent
	if as == nil {
		return false, nil
	}
	ck := as.ensureCockpitLocked()
	errText := localizeCockpitError(msg.ErrorCode, msg.Error)
	if msg.RequestID != "" {
		switch msg.RequestID {
		case ck.diffReqID:
			ck.diffLoading = false
			ck.diffErr = errText
			return true, nil
		case ck.filePreviewReqID:
			code := strings.ToLower(strings.TrimSpace(msg.ErrorCode))
			target := strings.TrimSpace(ck.filePreviewPath)
			cwd := as.effectiveTargetCwdLocked()
			if (code == "file_not_found" || strings.Contains(strings.ToLower(msg.Error), "not found")) &&
				!ck.filePreviewResolvedOnce &&
				cwd != "" &&
				target != "" &&
				!strings.ContainsAny(target, `/\`) {
				resolveReqID := protocol.NewID()
				ck.filePreviewResolvedOnce = true
				ck.filePreviewResolveReqID = resolveReqID
				ck.filePreviewLoading = true
				ck.filePreviewErr = ""
				return true, &protocol.AgentMessage{
					Type:      protocol.AgentMsgSearchFiles,
					RequestID: resolveReqID,
					Cwd:       cwd,
					Query:     target,
					Limit:     20,
				}
			}
			ck.filePreviewLoading = false
			ck.filePreviewErr = errText
			return true, nil
		case ck.filePreviewResolveReqID:
			ck.filePreviewResolveReqID = ""
			ck.filePreviewLoading = false
			ck.filePreviewErr = tr("File not found in workspace.")
			return true, nil
		case ck.atReqID:
			ck.atLoading = false
			return true, nil
		case ck.snapshotReqID:
			ck.snapshotLoading = false
			return false, nil
		case ck.reviewReqID:
			ck.reviewLoading = false
			ck.reviewErr = errText
			return true, nil
		case ck.hostPickerReqID:
			ck.hostPickerLoading = false
			ck.hostPickerErr = localizeHostFilePickerError(msg.ErrorCode, msg.Error)
			return true, nil
		case ck.hostAttachReqID:
			ck.hostAttachReqID = ""
			if ck.hostPickerOpen {
				ck.hostPickerErr = localizeHostFilePickerError(msg.ErrorCode, msg.Error)
				return true, nil
			}
			return false, nil
		}
	}
	if cs.handleAgentUpgradeErrorLocked(msg, errText) {
		return true, nil
	}
	return false, nil
}

func localizeCockpitError(code, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "not_git_repo":
		return tr("The selected workspace is not a Git repository.")
	case "file_not_found":
		return tr("File not found in workspace.")
	case "file_too_large":
		return tr("File exceeds the preview size limit.")
	case "binary_file":
		return tr("Binary files cannot be previewed as text.")
	case "snapshot_unavailable":
		return tr("Host screen snapshot is unavailable right now.")
	case "no_reviewer_available":
		return tr("No other enabled AI Agent is available for cross-review.")
	case "task_limit":
		return tr("Maximum concurrent background tasks reached.")
	case "browse_failed":
		return tr("Unable to open the remote folder.")
	case "path_forbidden":
		return tr("This remote path is outside the allowed directories.")
	case "invalid_path":
		return tr("The selected remote file cannot be attached.")
	default:
		return strings.TrimSpace(fallback)
	}
}
