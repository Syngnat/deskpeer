package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) toggleAgentToolsGroup(msgID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		if m.id == msgID {
			m.toolsUserToggled = true
			m.toolsExpanded = !m.toolsExpanded
			break
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) openAgentDiffDrawer() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.diffOpen = true
	ck.diffErr = ""
	as.mu.Unlock()
	cs.requestAgentDiff()
	cs.requestAgentGitStatus()
}

func (cs *controllerSession) closeAgentDiffDrawer() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.diffOpen = false
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) requestAgentDiff() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	ck := as.ensureCockpitLocked()
	if cwd == "" {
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
		Cwd:       cwd,
	}); err != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		ck.diffLoading = false
		ck.diffErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) toggleAgentDiffFileExpand(path string) {
	as := cs.ensureAgentState()
	p := strings.TrimSpace(path)
	if as == nil || p == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if ck.diffExpandedFiles == nil {
		ck.diffExpandedFiles = make(map[string]bool)
	}
	ck.diffExpandedFiles[p] = !ck.diffExpandedFiles[p]
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) armOrConfirmAgentDestructive(key string) bool {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(key) == "" {
		return false
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	confirmed := ck.armOrConfirmLocked(key)
	if !confirmed && ck.confirmNowFn == nil {
		armedKey := key
		ck.confirmTimer = time.AfterFunc(destructiveConfirmTTL+50*time.Millisecond, func() {
			if cs.closed.Load() {
				return
			}
			as.mu.Lock()
			expired := ck.confirmKey == armedKey && ck.activeConfirmKeyLocked() == ""
			as.mu.Unlock()
			if expired {
				cs.updateSessionUI(func() {})
			}
		})
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	return confirmed
}

func (cs *controllerSession) confirmOrRevertAgentDiffFile(path string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	if !cs.armOrConfirmAgentDestructive(uibridge.ConfirmKeyRevertFile(p)) {
		return
	}
	cs.revertAgentDiffFile(p)
}

func (cs *controllerSession) confirmOrRollbackAgentCheckpoint(checkpointID string) {
	cp := strings.TrimSpace(checkpointID)
	if cp == "" {
		return
	}
	if !cs.armOrConfirmAgentDestructive(uibridge.ConfirmKeyUndoCheckpoint(cp)) {
		return
	}
	cs.rollbackAgentCheckpoint(cp)
}

func (cs *controllerSession) confirmOrDeleteAgentSession(agentID, convID string) {
	cid := strings.TrimSpace(convID)
	if cid == "" {
		return
	}
	aid := strings.TrimSpace(agentID)
	if !cs.armOrConfirmAgentDestructive(uibridge.ConfirmKeyDeleteSession(aid, cid)) {
		return
	}
	delTrue := true
	cs.sendSessionMetaUpdate(aid, cid, nil, &delTrue, "")
}

func (cs *controllerSession) revertAgentDiffFile(path string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	as.mu.Unlock()
	if cwd == "" {
		return
	}
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitRevertFile,
		RequestID: protocol.NewID(),
		Cwd:       cwd,
		Path:      strings.TrimSpace(path),
	}); err != nil {
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) openAgentFilePreview(path string, line int) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	parsedPath, parsedLine := uibridge.ParseFileURLOrPath(path)
	if line <= 0 && parsedLine > 0 {
		line = parsedLine
	}
	reqID := protocol.NewID()
	startLine := 1
	if line > 20 {
		startLine = line - 20
	}
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	relPath := uibridge.RelativizeWorkspacePath(cwd, parsedPath)
	if as.activeWorktreePath != "" && strings.TrimSpace(as.currentCwd) != "" {
		relPath = uibridge.RelativizeWorkspacePath(strings.TrimSpace(as.currentCwd), relPath)
	}
	if relPath == "" {
		relPath = strings.TrimSpace(path)
	}
	ck := as.ensureCockpitLocked()
	ck.filePreviewOpen = true
	ck.filePreviewLoading = true
	ck.filePreviewErr = ""
	ck.filePreviewReqID = reqID
	ck.filePreviewPath = relPath
	ck.filePreviewLine = line
	ck.filePreviewResolveReqID = ""
	ck.filePreviewResolvedOnce = false
	ck.filePreview = &protocol.AgentFilePreview{Path: relPath}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgReadFile,
		RequestID: reqID,
		Cwd:       cwd,
		Path:      relPath,
		StartLine: startLine,
		MaxLines:  200,
	}); err != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		ck.filePreviewLoading = false
		ck.filePreviewErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) closeAgentFilePreview() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.filePreviewOpen = false
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func selectedAgentSlashCommandsLocked(as *sessionAgentState) []uibridge.AgentSlashCommand {
	if as == nil {
		return nil
	}
	desc := findAgentDescriptor(as.agents, as.selectedAgentID)
	if desc == nil || len(desc.SlashCommands) == 0 {
		return nil
	}
	out := make([]uibridge.AgentSlashCommand, 0, len(desc.SlashCommands))
	for _, sc := range desc.SlashCommands {
		out = append(out, uibridge.AgentSlashCommand{
			Command:     sc.Command,
			Description: sc.Description,
			Scope:       "cli",
		})
	}
	return out
}

func (cs *controllerSession) updateAgentComposerMenus(draft string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	atQuery, atActive := uibridge.ExtractAtQuery(draft)

	as.mu.Lock()
	slashCmds := uibridge.FilterSlashCommandsFor(draft, selectedAgentSlashCommandsLocked(as), tr)
	ck := as.ensureCockpitLocked()
	prevSlashOpen := ck.slashMenuOpen
	prevAtOpen := ck.atMenuOpen
	ck.slashMenuOpen = len(slashCmds) > 0
	ck.atMenuOpen = atActive
	prevQuery := ck.atQuery
	ck.atQuery = atQuery
	if !ck.slashMenuOpen && !ck.atMenuOpen {
		ck.activeMenuIdx = 0
	} else if ck.slashMenuOpen {
		if !prevSlashOpen {
			ck.activeMenuIdx = 0
		} else if ck.activeMenuIdx >= len(slashCmds) {
			ck.activeMenuIdx = max(0, len(slashCmds)-1)
		}
	} else if ck.atMenuOpen {
		if !prevAtOpen || atQuery != prevQuery {
			ck.activeMenuIdx = 0
		} else if len(ck.atMatches) > 0 && ck.activeMenuIdx >= len(ck.atMatches) {
			ck.activeMenuIdx = len(ck.atMatches) - 1
		}
	}
	cwd := as.effectiveTargetCwdLocked()
	needSearch := atActive && cwd != "" && (atQuery != prevQuery || len(ck.atMatches) == 0) && time.Since(ck.atLastSentAt) > 120*time.Millisecond
	var reqID string
	if needSearch {
		reqID = protocol.NewID()
		ck.atReqID = reqID
		ck.atLoading = true
		ck.atLastSentAt = time.Now()
	}
	as.mu.Unlock()

	if needSearch {
		_ = cs.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgSearchFiles,
			RequestID: reqID,
			Cwd:       cwd,
			Query:     atQuery,
			Limit:     20,
		})
	}
}

func (cs *controllerSession) dismissAgentComposerMenus() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	cr := as.ensureCrewLocked()
	changed := ck.slashMenuOpen || ck.atMenuOpen || as.modelPickerOpen || as.effortPickerOpen || cr.poolOpen
	ck.slashMenuOpen = false
	ck.atMenuOpen = false
	ck.activeMenuIdx = 0
	cr.poolOpen = false
	as.modelPickerOpen = false
	as.modelQuery = ""
	as.effortPickerOpen = false
	as.mu.Unlock()
	if changed {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) stepAgentComposerMenu(delta int) {
	as := cs.ensureAgentState()
	if as == nil || delta == 0 {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	count := 0
	if ck.slashMenuOpen {
		count = len(uibridge.FilterSlashCommandsFor(as.draft, selectedAgentSlashCommandsLocked(as), tr))
	} else if ck.atMenuOpen {
		count = len(ck.atMatches)
	}
	if count <= 0 {
		ck.activeMenuIdx = 0
		as.mu.Unlock()
		return
	}
	next := (ck.activeMenuIdx + (delta % count) + count) % count
	ck.activeMenuIdx = next
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) selectAgentSlashCommand(cmd string) {
	trimmed := strings.TrimSpace(cmd)
	c := strings.ToLower(trimmed)
	as := cs.ensureAgentState()
	if !uibridge.IsDeskPeerSlashShortcut(c) {
		if as != nil && trimmed != "" {
			if !strings.HasPrefix(trimmed, "/") {
				trimmed = "/" + trimmed
			}
			as.mu.Lock()
			as.draft = trimmed + " "
			if strings.EqualFold(trimmed, "/crew") {
				cr := as.ensureCrewLocked()
				if !as.catalogLoaded || cr.supportsCrew {
					cr.modeEnabled = true
				}
			}
			ck := as.ensureCockpitLocked()
			ck.slashMenuOpen = false
			ck.activeMenuIdx = 0
			as.composerFocusPending = true
			as.composerSyncPending = true
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
		}
		return
	}
	cs.setAgentDraft("")
	if as != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		ck.slashMenuOpen = false
		ck.activeMenuIdx = 0
		as.composerSyncPending = true
		as.mu.Unlock()
	}
	switch c {
	case "/diff":
		cs.openAgentDiffDrawer()
	case "/test":
		_ = cs.submitAgentDraft("Run the project tests and report any failures.")
	case "/undo":
		cs.rollbackLatestCheckpoint()
	case "/status":
		cs.toggleAgentTasksDrawer()
	case "/screenshot":
		cs.captureHostSnapshot()
	case "/review":
		cs.runAgentCrossReview("")
	case "/handoff":
		cs.openAgentHandoffModal()
	}
}

func (cs *controllerSession) selectAgentAtFile(path string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(path) == "" {
		return
	}
	as.mu.Lock()
	as.draft = uibridge.ApplyAtCompletion(as.draft, path)
	ck := as.ensureCockpitLocked()
	ck.atMenuOpen = false
	ck.atQuery = ""
	ck.activeMenuIdx = 0
	as.composerFocusPending = true
	as.composerSyncPending = true
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) captureHostSnapshot() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	ck := as.ensureCockpitLocked()
	ck.snapshotLoading = true
	ck.snapshotReqID = reqID
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHostSnapshot,
		RequestID: reqID,
		Cwd:       cwd,
		MaxWidth:  1280,
	}); err != nil {
		as.mu.Lock()
		as.ensureCockpitLocked().snapshotLoading = false
		as.mu.Unlock()
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) attachSnapshotToPrompt(artifactID string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(artifactID) == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	dl, ok := ck.artifactsByID[strings.TrimSpace(artifactID)]
	if !ok {
		as.mu.Unlock()
		return
	}
	attID := strings.TrimSpace(dl.state.AttachmentID)
	if attID == "" && dl.attachment != nil {
		attID = strings.TrimSpace(dl.attachment.ID)
	}
	if attID == "" {
		as.mu.Unlock()
		cs.showSessionToast(tr("Snapshot is not staged as an attachment"), badgeNeutral)
		return
	}
	for _, existing := range as.pendingAttachments {
		if existing.id == attID {
			as.mu.Unlock()
			return
		}
	}
	var snapPreview []byte
	if len(dl.state.Data) > 0 {
		snapPreview = append([]byte(nil), dl.state.Data...)
	}
	as.pendingAttachments = append(as.pendingAttachments, &agentPendingAttachment{
		id:          attID,
		name:        nonEmptyString(dl.state.Name, "host-snapshot.png"),
		mimeType:    nonEmptyString(dl.state.MimeType, "image/png"),
		size:        dl.state.Size,
		isImage:     true,
		relPath:     dl.state.RelPath,
		previewData: snapPreview,
		ready:       true,
		progress:    1,
	})
	if len(snapPreview) > 0 {
		ck.artifactsByID[attID] = &agentArtifactDownload{
			state: uibridge.AgentArtifactState{
				ID:       attID,
				Name:     nonEmptyString(dl.state.Name, "host-snapshot.png"),
				MimeType: nonEmptyString(dl.state.MimeType, "image/png"),
				Size:     dl.state.Size,
				IsImage:  true,
				RelPath:  dl.state.RelPath,
				Data:     snapPreview,
			},
		}
	}
	as.mu.Unlock()
	cs.showSessionToast(tr("Snapshot attached to prompt"), badgeSuccess)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) downloadAgentArtifact(artifactID, relPath string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgDownloadArtifact,
		RequestID:  protocol.NewID(),
		Cwd:        cwd,
		ArtifactID: strings.TrimSpace(artifactID),
		Path:       strings.TrimSpace(relPath),
	}); err != nil {
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) findMessageArtifactLocked(as *sessionAgentState, artifactID string) (uibridge.AgentArtifactState, bool) {
	for i := len(as.messages) - 1; i >= 0; i-- {
		for _, art := range as.messages[i].artifacts {
			if art.ID == artifactID {
				return art, true
			}
		}
		for _, att := range as.messages[i].attachments {
			if att.ID == artifactID {
				return uibridge.AgentArtifactState{
					ID:       att.ID,
					Name:     att.Name,
					MimeType: att.MimeType,
					Size:     att.Size,
					IsImage:  att.IsImage,
					RelPath:  att.RelPath,
					Data:     att.PreviewData,
				}, true
			}
		}
	}
	for _, att := range as.pendingAttachments {
		if att.id == artifactID {
			return uibridge.AgentArtifactState{
				ID:       att.id,
				Name:     att.name,
				MimeType: att.mimeType,
				Size:     att.size,
				IsImage:  att.isImage,
				RelPath:  att.relPath,
				Data:     att.previewData,
			}, true
		}
	}
	return uibridge.AgentArtifactState{}, false
}

func (cs *controllerSession) openArtifactPreview(artifactID string) {
	as := cs.ensureAgentState()
	id := strings.TrimSpace(artifactID)
	if as == nil || id == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.previewArtifactID = id
	dl, ok := ck.artifactsByID[id]
	if !ok {
		if art, found := cs.findMessageArtifactLocked(as, id); found {
			dl = &agentArtifactDownload{state: art}
		} else {
			dl = &agentArtifactDownload{state: uibridge.AgentArtifactState{ID: id, Name: id}}
		}
		ck.artifactsByID[id] = dl
	}
	needDownload := !dl.state.Loading && len(dl.state.Data) == 0
	if needDownload {
		dl.state.Loading = true
		dl.state.ErrorText = ""
	}
	relPath := dl.state.RelPath
	as.mu.Unlock()
	if needDownload {
		cs.downloadAgentArtifact(id, relPath)
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) closeArtifactPreview() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().previewArtifactID = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) saveArtifactLocal(artifactID string) {
	as := cs.ensureAgentState()
	id := strings.TrimSpace(artifactID)
	if as == nil || id == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	dl, ok := ck.artifactsByID[id]
	if !ok {
		if art, found := cs.findMessageArtifactLocked(as, id); found {
			dl = &agentArtifactDownload{state: art}
		} else {
			dl = &agentArtifactDownload{state: uibridge.AgentArtifactState{ID: id, Name: id}}
		}
		ck.artifactsByID[id] = dl
	}
	if len(dl.state.Data) == 0 {
		dl.saveOnDone = true
		needDownload := !dl.state.Loading
		if needDownload {
			dl.state.Loading = true
			dl.state.ErrorText = ""
		}
		relPath := dl.state.RelPath
		as.mu.Unlock()
		if needDownload {
			cs.downloadAgentArtifact(id, relPath)
		}
		cs.updateSessionUI(func() {})
		return
	}
	name := nonEmptyString(dl.state.Name, "artifact.bin")
	data := append([]byte(nil), dl.state.Data...)
	as.mu.Unlock()
	cs.promptSaveArtifactBytes(name, data)
}

func (cs *controllerSession) promptSaveArtifactBytes(name string, data []byte) {
	if cs != nil && cs.agent != nil {
		cs.agent.mu.Lock()
		var saveFn func(string, []byte)
		if cs.agent.cockpit != nil {
			saveFn = cs.agent.cockpit.saveArtifactFn
		}
		cs.agent.mu.Unlock()
		if saveFn != nil {
			saveFn(name, data)
			return
		}
	}
	var parent *mygo.Window
	if cs.app != nil {
		parent = cs.app.sessionWin.Load()
	}
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       tr("Save artifact"),
			DefaultPath: filepath.Base(name),
		})
		if err != nil || strings.TrimSpace(dest) == "" {
			return
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			cs.showSessionToast(readableError(err), badgeDanger)
			return
		}
		cs.showSessionToast(trf("Saved %s", filepath.Base(dest)), badgeSuccess)
	}()
}

func (cs *controllerSession) selectApprovalPolicy(policy string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.approvalPolicyUserSet = true
	ck.approvalPolicy = protocol.NormalizeAgentApprovalPolicy(policy)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) submitApprovalDecision(taskID, runID, approvalID, decision string) {
	cs.submitApprovalDecisionOption(taskID, runID, approvalID, decision, "")
}

func (cs *controllerSession) rollbackLatestCheckpoint() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	var cpID string
	as.mu.Lock()
	for i := len(as.messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(as.messages[i].checkpointID) != "" {
			cpID = strings.TrimSpace(as.messages[i].checkpointID)
			break
		}
	}
	as.mu.Unlock()
	if cpID == "" {
		cs.showSessionToast(tr("No checkpoint available to rollback"), badgeNeutral)
		return
	}
	cs.rollbackAgentCheckpoint(cpID)
}

func (cs *controllerSession) rollbackAgentCheckpoint(checkpointID string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(checkpointID) == "" {
		return
	}
	as.mu.Lock()
	cwd := as.effectiveTargetCwdLocked()
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgRollbackCheckpoint,
		RequestID:    protocol.NewID(),
		Cwd:          cwd,
		CheckpointID: strings.TrimSpace(checkpointID),
	}); err != nil {
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) toggleAgentTasksDrawer() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.tasksOpen = !ck.tasksOpen
	open := ck.tasksOpen
	as.mu.Unlock()
	if open {
		cs.refreshAgentTasks()
	} else {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) refreshAgentTasks() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().tasksLoading = true
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskList,
		RequestID: protocol.NewID(),
	}); err != nil {
		as.mu.Lock()
		as.ensureCockpitLocked().tasksLoading = false
		as.mu.Unlock()
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) subscribeAgentTask(taskID string) {
	as := cs.ensureAgentState()
	tid := strings.TrimSpace(taskID)
	if as == nil || tid == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	var matchedTask *protocol.AgentTaskSummary
	var targetRunID string
	for i := range ck.tasks {
		if ck.tasks[i].TaskID == tid {
			cp := ck.tasks[i]
			matchedTask = &cp
			targetRunID = strings.TrimSpace(cp.RunID)
			break
		}
	}
	bg := as.findBackgroundRunLocked(tid, tid)
	if targetRunID == "" && bg != nil {
		targetRunID = strings.TrimSpace(bg.runID)
	}
	if ck.activeTaskID != tid && !as.isCrewWorkerTaskLocked(tid, matchedTask) {
		var taskConvID, taskAgentID, taskCwd, taskTitle string
		var taskUpdatedAt int64
		if matchedTask != nil {
			taskConvID = strings.TrimSpace(matchedTask.ConversationID)
			taskAgentID = strings.TrimSpace(matchedTask.AgentID)
			taskCwd = strings.TrimSpace(matchedTask.Cwd)
			taskTitle = cleanTaskPromptTitle(matchedTask.Title)
			taskUpdatedAt = matchedTask.UpdatedAt
		}
		if bg != nil {
			if taskConvID == "" {
				taskConvID = strings.TrimSpace(bg.conversationID)
			}
			if taskAgentID == "" {
				taskAgentID = strings.TrimSpace(bg.agentID)
			}
			if taskCwd == "" {
				taskCwd = strings.TrimSpace(bg.cwd)
			}
			if strings.TrimSpace(bg.prompt) != "" {
				taskTitle = bg.prompt
			}
		}
		if taskConvID != "" {
			as.upsertRecentSessionFromActivityLocked(taskAgentID, taskCwd, taskConvID, taskTitle, taskUpdatedAt)
			ck.tasksOpen = false
			as.mu.Unlock()
			cs.selectAgentHistoryFor(taskAgentID, taskConvID)
			as.mu.Lock()
			if ck2 := as.ensureCockpitLocked(); ck2.activeTaskID == "" && as.conversationID == taskConvID {
				ck2.activeTaskID = tid
			}
			as.mu.Unlock()
			return
		}
	}
	var sinceSeq int64
	if ck.activeTaskID == tid {
		sinceSeq = ck.taskSeqs[tid]
	} else {
		delete(ck.taskSeqs, tid)
		if as.activeRunID != "" && as.activeRunID != tid && (targetRunID == "" || as.activeRunID != targetRunID) {
			as.detachActiveRunForNavigationLocked()
		}
	}
	delete(as.discardedRuns, tid)
	if targetRunID != "" {
		delete(as.discardedRuns, targetRunID)
	}
	ck.activeTaskID = tid
	ck.tasksOpen = false
	as.mu.Unlock()
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskSubscribe,
		RequestID: protocol.NewID(),
		TaskID:    tid,
		SinceSeq:  sinceSeq,
	}); err != nil {
		cs.setAgentErrText(err.Error())
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) cancelAgentTask(taskID string) {
	if strings.TrimSpace(taskID) == "" {
		return
	}
	_ = cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskCancel,
		RequestID: protocol.NewID(),
		TaskID:    strings.TrimSpace(taskID),
	})
}

func (cs *controllerSession) deleteAgentTask(taskID string) {
	if strings.TrimSpace(taskID) == "" {
		return
	}
	_ = cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskDelete,
		RequestID: protocol.NewID(),
		TaskID:    strings.TrimSpace(taskID),
	})
}

func (cs *controllerSession) openAgentHandoffModal() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().handoffOpen = true
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) closeAgentHandoffModal() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().handoffOpen = false
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentHandoffNote(note string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().handoffNote = note
	as.mu.Unlock()
}

func (cs *controllerSession) handoffToAgent(targetAgentID, note string) {
	as := cs.ensureAgentState()
	if as == nil || strings.TrimSpace(targetAgentID) == "" {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	msg := protocol.AgentMessage{
		Type:           protocol.AgentMsgHandoff,
		RequestID:      protocol.NewID(),
		AgentID:        strings.TrimSpace(targetAgentID),
		SourceTaskID:   ck.activeTaskID,
		SourceAgentID:  as.selectedAgentID,
		ConversationID: as.conversationID,
		Cwd:            as.currentCwd,
		Prompt:         strings.TrimSpace(note),
		ApprovalPolicy: ck.approvalPolicy,
	}
	as.mu.Unlock()
	if err := cs.sendAgentMsg(msg); err != nil {
		cs.setAgentErrText(err.Error())
	}
}

func (cs *controllerSession) runAgentCrossReview(reviewerAgentID string) {
	cs.startAgentCrossReview(reviewerAgentID, true)
}

func (cs *controllerSession) runAgentCrossReviewInline(reviewerAgentID string) {
	cs.startAgentCrossReview(reviewerAgentID, false)
}

func (cs *controllerSession) startAgentCrossReview(reviewerAgentID string, openDrawer bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if openDrawer {
		ck.reviewOpen = true
	}
	ck.reviewLoading = true
	ck.reviewErr = ""
	ck.reviewReqID = reqID
	cwd := as.effectiveTargetCwdLocked()
	srcAgent := as.selectedAgentID
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:          protocol.AgentMsgCrossReview,
		RequestID:     reqID,
		Cwd:           cwd,
		AgentID:       strings.TrimSpace(reviewerAgentID),
		SourceAgentID: srcAgent,
	}); err != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		ck.reviewLoading = false
		ck.reviewErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) closeAgentCrossReview() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.ensureCockpitLocked().reviewOpen = false
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleReviewFinding(findingID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.reviewChecked[findingID] = !ck.reviewChecked[findingID]
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) fixSelectedReviewFindings() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	var items []uibridge.AgentReviewFindingState
	if ck.review != nil {
		for _, f := range ck.review.Findings {
			items = append(items, uibridge.AgentReviewFindingState{
				ID:         f.ID,
				Severity:   f.Severity,
				File:       f.File,
				Line:       f.Line,
				Title:      f.Title,
				Detail:     f.Detail,
				Suggestion: f.Suggestion,
				Selected:   ck.reviewChecked[f.ID],
			})
		}
	}
	prompt := uibridge.FormatReviewFindingsPrompt(items, tr)
	if prompt == "" {
		as.mu.Unlock()
		cs.showSessionToast(tr("Select at least one finding to fix"), badgeNeutral)
		return
	}
	ck.reviewOpen = false
	as.mu.Unlock()
	_ = cs.submitAgentDraft(prompt)
}

var _ = fmt.Sprintf
