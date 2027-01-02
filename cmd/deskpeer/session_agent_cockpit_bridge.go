package main

import (
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) cockpitSnapshotLocked(as *sessionAgentState) uibridge.AgentCockpitState {
	ck := as.ensureCockpitLocked()
	slashCmds := uibridge.FilterSlashCommandsFor(as.draft, selectedAgentSlashCommandsLocked(as), tr)
	activeIdx := ck.activeMenuIdx
	if ck.slashMenuOpen {
		if len(slashCmds) == 0 {
			activeIdx = 0
		} else if activeIdx < 0 || activeIdx >= len(slashCmds) {
			activeIdx = 0
		}
	} else if ck.atMenuOpen {
		if len(ck.atMatches) == 0 {
			activeIdx = 0
		} else if activeIdx < 0 || activeIdx >= len(ck.atMatches) {
			activeIdx = 0
		}
	} else {
		activeIdx = 0
	}
	var diffExpandedCopy map[string]bool
	if len(ck.diffExpandedFiles) > 0 {
		diffExpandedCopy = make(map[string]bool, len(ck.diffExpandedFiles))
		for k, v := range ck.diffExpandedFiles {
			if v {
				diffExpandedCopy[k] = true
			}
		}
	}
	out := uibridge.AgentCockpitState{
		ApprovalPolicy:   nonEmptyString(ck.approvalPolicy, protocol.AgentApprovalPolicyBalanced),
		SupportsSnapshot: ck.supportsSnapshot,
		SupportsTasks:    ck.supportsTasks,
		SnapshotLoading:  ck.snapshotLoading,
		AtMenuOpen:       ck.atMenuOpen,
		AtQuery:          ck.atQuery,
		AtLoading:        ck.atLoading,
		SlashMenuOpen:    ck.slashMenuOpen,
		SlashCommands:    slashCmds,
		ActiveMenuIndex:  activeIdx,
		ArmedConfirmKey:  ck.activeConfirmKeyLocked(),
		TasksOpen:        ck.tasksOpen,
		TasksLoading:     ck.tasksLoading,
		ActiveTaskID:     ck.activeTaskID,
		HandoffOpen:      ck.handoffOpen,
		HandoffNote:      ck.handoffNote,
		CanEscalate:      cs.canEscalateAgentSession(),
	}
	if ck.latestSnapshot != nil {
		cp := *ck.latestSnapshot
		out.LatestSnapshot = &cp
	}
	if ck.previewArtifactID != "" {
		if dl, ok := ck.artifactsByID[ck.previewArtifactID]; ok {
			cp := dl.state
			out.PreviewArtifact = &cp
		}
	}
	out.Diff = uibridge.AgentDiffState{
		Open:          ck.diffOpen,
		Loading:       ck.diffLoading,
		ErrorText:     ck.diffErr,
		ExpandedFiles: diffExpandedCopy,
	}
	if ck.diff != nil {
		out.Diff.IsGitRepo = ck.diff.IsGitRepo
		out.Diff.Branch = ck.diff.Branch
		out.Diff.HeadSHA = ck.diff.HeadSHA
		out.Diff.TotalFiles = ck.diff.TotalFiles
		out.Diff.TotalAdditions = ck.diff.TotalAdditions
		out.Diff.TotalDeletions = ck.diff.TotalDeletions
		out.Diff.Truncated = ck.diff.Truncated
		for _, f := range ck.diff.Files {
			df := uibridge.AgentDiffFileState{
				Path: f.Path, OldPath: f.OldPath, Status: f.Status,
				Additions: f.Additions, Deletions: f.Deletions,
				Binary: f.Binary, Truncated: f.Truncated,
			}
			for _, h := range f.Hunks {
				df.Hunks = append(df.Hunks, uibridge.AgentDiffHunkState{
					Header: h.Header, OldStart: h.OldStart, OldLines: h.OldLines,
					NewStart: h.NewStart, NewLines: h.NewLines,
					Lines: append([]string(nil), h.Lines...),
				})
			}
			out.Diff.Files = append(out.Diff.Files, df)
		}
	}
	out.FilePreview = uibridge.AgentFilePreviewState{
		Open: ck.filePreviewOpen, Loading: ck.filePreviewLoading, ErrorText: ck.filePreviewErr,
	}
	if ck.filePreview != nil {
		out.FilePreview.Path = ck.filePreview.Path
		out.FilePreview.Content = ck.filePreview.Content
		out.FilePreview.StartLine = ck.filePreview.StartLine
		out.FilePreview.EndLine = ck.filePreview.EndLine
		out.FilePreview.TotalLines = ck.filePreview.TotalLines
		out.FilePreview.Size = ck.filePreview.Size
		out.FilePreview.Truncated = ck.filePreview.Truncated
		out.FilePreview.Binary = ck.filePreview.Binary
		out.FilePreview.Language = ck.filePreview.Language
	}
	for _, m := range ck.atMatches {
		out.AtMatches = append(out.AtMatches, uibridge.AgentFileMatchState{
			Path: m.Path, Name: m.Name, Size: m.Size, Score: m.Score,
		})
	}
	for _, t := range ck.tasks {
		ts := uibridge.AgentTaskState{
			TaskID: t.TaskID, RunID: t.RunID, AgentID: t.AgentID, AgentName: t.AgentName,
			Cwd: t.Cwd, ConversationID: t.ConversationID, Title: t.Title, Status: t.Status,
			Mode: t.Mode, ApprovalPolicy: t.ApprovalPolicy, ChangedFiles: t.ChangedFiles,
			CheckpointID: t.CheckpointID, LastSeq: t.LastSeq, ErrorText: t.Error,
		}
		if t.UpdatedAt > 0 {
			ts.UpdatedLabel = time.Unix(t.UpdatedAt, 0).Local().Format("15:04:05")
		}
		if t.PendingApproval != nil {
			ts.PendingApproval = approvalStateFromProtocol(t.TaskID, t.RunID, t.PendingApproval)
		}
		if t.PendingQuestion != nil {
			ts.PendingQuestion = questionStateFromProtocol(t.TaskID, t.RunID, t.PendingQuestion)
		}
		out.Tasks = append(out.Tasks, ts)
	}
	out.Review = uibridge.AgentReviewState{
		Open: ck.reviewOpen, Loading: ck.reviewLoading, ErrorText: ck.reviewErr,
	}
	if ck.review != nil {
		out.Review.ReviewerAgentID = ck.review.ReviewerAgentID
		out.Review.ReviewerAgentName = ck.review.ReviewerAgentName
		out.Review.Summary = ck.review.Summary
		out.Review.RawOutput = ck.review.RawOutput
		out.Review.DurationMs = ck.review.DurationMs
		for _, f := range ck.review.Findings {
			out.Review.Findings = append(out.Review.Findings, uibridge.AgentReviewFindingState{
				ID: f.ID, Severity: f.Severity, File: f.File, Line: f.Line,
				Title: f.Title, Detail: f.Detail, Suggestion: f.Suggestion,
				Selected: ck.reviewChecked[f.ID],
			})
		}
	}
	out.HostFilePicker = cs.hostFilePickerSnapshotLocked(as)
	out.Upgrade = cs.buildAgentUpgradeSnapshotLocked(as)
	return out
}

func (a *app) buildAgentCockpitActions(cs *controllerSession) uibridge.AgentCockpitActions {
	return uibridge.AgentCockpitActions{
		ToggleToolsGroup:       func(mid string) { cs.toggleAgentToolsGroup(mid) },
		OpenDiff:               func() { cs.openAgentDiffDrawer() },
		CloseDiff:              func() { cs.closeAgentDiffDrawer() },
		RefreshDiff:            func() { cs.requestAgentDiff() },
		ToggleDiffFileExpand:   func(p string) { cs.toggleAgentDiffFileExpand(p) },
		RevertDiffFile:         func(p string) { cs.confirmOrRevertAgentDiffFile(p) },
		OpenFilePreview:        func(p string, l int) { cs.openAgentFilePreview(p, l) },
		CloseFilePreview:       func() { cs.closeAgentFilePreview() },
		StepComposerMenu:       func(d int) { cs.stepAgentComposerMenu(d) },
		SelectSlashCommand:     func(cmd string) { cs.selectAgentSlashCommand(cmd) },
		SelectAtFile:           func(p string) { cs.selectAgentAtFile(p) },
		CaptureSnapshot:        func() { cs.captureHostSnapshot() },
		AttachSnapshotToPrompt: func(id string) { cs.attachSnapshotToPrompt(id) },
		DownloadArtifact:       func(id, rel string) { cs.downloadAgentArtifact(id, rel) },
		PreviewArtifact:        func(id string) { cs.openArtifactPreview(id) },
		CloseArtifactPreview:   func() { cs.closeArtifactPreview() },
		SaveArtifactLocal:      func(id string) { cs.saveArtifactLocal(id) },
		SelectApprovalPolicy:   func(p string) { cs.selectApprovalPolicy(p) },
		DecideApproval:         func(tid, rid, aid, dec string) { cs.submitApprovalDecision(tid, rid, aid, dec) },
		DecideApprovalOption:   func(tid, rid, aid, dec, optID string) { cs.submitApprovalDecisionOption(tid, rid, aid, dec, optID) },
		ToggleQuestionChoice:   func(qid, iid, cid string) { cs.toggleAgentQuestionChoice(qid, iid, cid) },
		ChangeQuestionOther:    func(qid, iid, txt string) { cs.setAgentQuestionOtherText(qid, iid, txt) },
		SubmitQuestion:         func(tid, rid, qid string) { cs.submitAgentQuestionAnswer(tid, rid, qid) },
		CancelQuestion:         func(tid, rid, qid string) { cs.cancelAgentQuestion(tid, rid, qid) },
		RollbackCheckpoint:     func(cp string) { cs.confirmOrRollbackAgentCheckpoint(cp) },
		ToggleTasksDrawer:      func() { cs.toggleAgentTasksDrawer() },
		RefreshTasks:           func() { cs.refreshAgentTasks() },
		SubscribeTask:          func(tid string) { cs.subscribeAgentTask(tid) },
		CancelTask:             func(tid string) { cs.cancelAgentTask(tid) },
		DeleteTask:             func(tid string) { cs.deleteAgentTask(tid) },
		OpenHandoffModal:       func() { cs.openAgentHandoffModal() },
		CloseHandoffModal:      func() { cs.closeAgentHandoffModal() },
		ChangeHandoffNote:      func(n string) { cs.setAgentHandoffNote(n) },
		SubmitHandoff:          func(aid, n string) { cs.handoffToAgent(aid, n) },
		OpenCrossReview:        func(aid string) { cs.runAgentCrossReview(aid) },
		RunCrossReviewInline:   func(aid string) { cs.runAgentCrossReviewInline(aid) },
		CloseCrossReview:       func() { cs.closeAgentCrossReview() },
		ToggleReviewFinding:    func(fid string) { cs.toggleReviewFinding(fid) },
		FixSelectedFindings:    func() { cs.fixSelectedReviewFindings() },
		OpenHostFilePicker:     func() { cs.openAgentHostFilePicker() },
		CloseHostFilePicker:    func() { cs.closeAgentHostFilePicker() },
		BrowseHostFiles:        func(p string, allDisks bool) { cs.browseAgentHostFiles(p, allDisks) },
		ChangeHostFileQuery:    func(q string) { cs.setAgentHostFileQuery(q) },
		AttachHostFile:         func(p string) { cs.attachAgentHostFile(p) },
		EscalateSession:        func(target string) { cs.escalateAgentSession(target) },
		EscalateSessionAt:      func(target, cwd string) { cs.escalateAgentSessionAt(target, cwd) },
		Upgrade:                a.buildAgentUpgradeActions(cs),
	}
}
