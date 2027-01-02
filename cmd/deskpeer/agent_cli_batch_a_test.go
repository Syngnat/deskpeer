package main

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func setupBatchAAgentFixture(t *testing.T, preset string) (*app, *controllerSession, func() []protocol.AgentMessage, func()) {
	t.Helper()
	a, cs, _ := setupAgentUXFixture(t, preset)
	var mu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}
	snapshotSent := func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	clearSent := func() {
		mu.Lock()
		sent = nil
		mu.Unlock()
	}
	return a, cs, snapshotSent, clearSent
}

func TestAgentBatchAWorkspaceSwitchIsolatesCockpitAndRejectsStaleResponses(t *testing.T) {
	_, cs, _, _ := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()

	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.diffReqID = "diff-proj-a"
	ck.diff = &protocol.AgentGitDiff{
		Files: []protocol.AgentGitFileDiff{{Path: "only-in-a.go", Status: "M"}},
	}
	ck.filePreviewOpen = true
	ck.filePreviewReqID = "fp-proj-a"
	ck.filePreviewPath = "only-in-a.go"
	ck.filePreview = &protocol.AgentFilePreview{Path: "only-in-a.go", Content: "package a\n"}
	ck.atMenuOpen = true
	ck.atReqID = "at-proj-a"
	ck.atMatches = []protocol.AgentFileMatch{{Path: "only-in-a.go"}}
	ck.reviewReqID = "rev-proj-a"
	ck.review = &protocol.AgentReviewResult{Summary: "repo-a review"}
	up := ck.ensureUpgradeLocked()
	up.gitReqID = "gst-proj-a"
	up.gitStatus = &protocol.AgentGitStatus{Branch: "feat-a"}
	up.commitDraft = "wip repo a"
	up.worktreeReqID = "wtl-proj-a"
	up.worktrees = []protocol.AgentWorktreeInfo{{Path: "/work/proj-a/.wt/1", Branch: "wt-a"}}
	up.contextReqID = "ctx-proj-a"
	up.context = &protocol.AgentWorkspaceContext{Cwd: "/work/proj-a"}
	as.activeWorktreePath = "/work/proj-a/.wt/1"
	as.activeWorktreeBranch = "wt-a"
	as.mu.Unlock()

	// Switch workspace to /work/proj-b.
	cs.selectAgentCwd("/work/proj-b")

	snap := cs.agentSnapshot()
	if snap.CurrentCwd != "/work/proj-b" {
		t.Fatalf("CurrentCwd = %q, want /work/proj-b", snap.CurrentCwd)
	}
	if len(snap.Cockpit.Diff.Files) != 0 || snap.Cockpit.FilePreview.Open || snap.Cockpit.FilePreview.Content != "" ||
		len(snap.Cockpit.AtMatches) != 0 || snap.Cockpit.Review.Summary != "" {
		t.Fatalf("expected /work/proj-a cockpit state cleared on workspace switch, got %+v", snap.Cockpit)
	}
	if snap.Cockpit.Upgrade.GitStatus != nil || snap.Cockpit.Upgrade.CommitDraft != "" ||
		len(snap.Cockpit.Upgrade.Worktrees) != 0 || snap.Cockpit.Upgrade.Context != nil {
		t.Fatalf("expected /work/proj-a upgrade state cleared on workspace switch, got %+v", snap.Cockpit.Upgrade)
	}

	// Late in-flight responses from /work/proj-a MUST be dropped.
	cs.handleGitDiffResult(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitDiffResult,
		RequestID: "diff-proj-a",
		GitDiff:   &protocol.AgentGitDiff{Files: []protocol.AgentGitFileDiff{{Path: "stale-a.go"}}},
	})
	cs.handleFilePreviewResult(protocol.AgentMessage{
		Type:        protocol.AgentMsgFilePreview,
		RequestID:   "fp-proj-a",
		FilePreview: &protocol.AgentFilePreview{Path: "stale-a.go", Content: "stale"},
	})
	cs.handleReviewResult(protocol.AgentMessage{
		Type:      protocol.AgentMsgReviewResult,
		RequestID: "rev-proj-a",
		Review:    &protocol.AgentReviewResult{Summary: "stale review"},
	})
	cs.handleAgentUpgradeMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitStatusResult,
		RequestID: "gst-proj-a",
		GitStatus: &protocol.AgentGitStatus{Branch: "stale-branch"},
	})
	cs.handleAgentUpgradeMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorktreeListResult,
		RequestID: "wtl-proj-a",
		Worktrees: []protocol.AgentWorktreeInfo{{Path: "/work/proj-a/.wt/stale"}},
	})
	cs.handleAgentUpgradeMessage(protocol.AgentMessage{
		Type:             protocol.AgentMsgWorkspaceContextResult,
		RequestID:        "ctx-proj-a",
		WorkspaceContext: &protocol.AgentWorkspaceContext{Cwd: "/work/proj-a"},
	})

	snapAfter := cs.agentSnapshot()
	if len(snapAfter.Cockpit.Diff.Files) != 0 || snapAfter.Cockpit.FilePreview.Content != "" || snapAfter.Cockpit.Review.Summary != "" ||
		snapAfter.Cockpit.Upgrade.GitStatus != nil || len(snapAfter.Cockpit.Upgrade.Worktrees) != 0 || snapAfter.Cockpit.Upgrade.Context != nil {
		t.Fatalf("stale /work/proj-a responses leaked into /work/proj-b: cockpit=%+v upgrade=%+v", snapAfter.Cockpit, snapAfter.Cockpit.Upgrade)
	}
}

func TestAgentBatchAActiveWorktreeCwdRoutingAndLifecycle(t *testing.T) {
	_, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()
	as.mu.Lock()
	as.ready.Store(true)
	as.ensureCockpitLocked().ensureUpgradeLocked().useWorktree = true
	as.mu.Unlock()

	if !cs.submitAgentDraft("refactor in isolated worktree") {
		t.Fatal("submitAgentDraft failed")
	}
	var runID string
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgRun {
			runID = m.RunID
			if !m.UseWorktree {
				t.Fatal("expected UseWorktree=true on AgentMsgRun")
			}
		}
	}
	if runID == "" {
		t.Fatal("missing AgentMsgRun")
	}

	wtPath := "/work/proj-a/.deskpeer-worktrees/wt-run1"
	cs.handleAgentStreamEventMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgEvent,
		RunID:        runID,
		WorktreePath: wtPath,
		Branch:       "deskpeer/wt-run1",
		Event: &protocol.AgentStreamEvent{
			Kind: protocol.AgentEventTextDelta,
			Text: "Editing inside worktree...",
		},
	})

	clearSent()
	as.mu.Lock()
	as.ensureCockpitLocked().ensureUpgradeLocked().commitDraft = "test worktree commit"
	as.mu.Unlock()

	cs.requestAgentDiff()
	cs.requestAgentGitStatus()
	cs.stageAgentGitFile("pkg/foo.go", true)
	cs.submitAgentGitCommit()
	cs.revertAgentDiffFile("pkg/foo.go")
	cs.rollbackAgentCheckpoint("cp-wt-1")
	cs.openAgentFilePreview(wtPath+"/pkg/foo.go", 12)
	cs.updateAgentComposerMenus("inspect @foo")

	wantTypes := map[string]bool{
		protocol.AgentMsgGitDiff:            false,
		protocol.AgentMsgGitStatus:          false,
		protocol.AgentMsgGitStage:           false,
		protocol.AgentMsgGitCommit:          false,
		protocol.AgentMsgGitRevertFile:      false,
		protocol.AgentMsgRollbackCheckpoint: false,
		protocol.AgentMsgReadFile:           false,
		protocol.AgentMsgSearchFiles:        false,
	}
	for _, m := range snapshotSent() {
		if _, ok := wantTypes[m.Type]; !ok {
			continue
		}
		wantTypes[m.Type] = true
		if m.Cwd != wtPath {
			t.Fatalf("%s Cwd = %q, want activeWorktreePath %q", m.Type, m.Cwd, wtPath)
		}
		if m.Type == protocol.AgentMsgReadFile && m.Path != "pkg/foo.go" {
			t.Fatalf("read_file Path = %q, want relativized pkg/foo.go", m.Path)
		}
	}
	for typ, seen := range wantTypes {
		if !seen {
			t.Fatalf("expected %s to be sent", typ)
		}
	}

	// Applying/removing the worktree clears activeWorktreePath so subsequent diff targets /work/proj-a.
	clearSent()
	cs.handleAgentUpgradeMessage(protocol.AgentMessage{
		Type:         protocol.AgentMsgWorktreeActionResult,
		OK:           true,
		WorktreePath: wtPath,
		Message:      "Applied worktree",
	})
	foundBaseDiff := false
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgGitDiff {
			foundBaseDiff = true
			if m.Cwd != "/work/proj-a" {
				t.Fatalf("post-apply git_diff Cwd = %q, want /work/proj-a", m.Cwd)
			}
		}
	}
	if !foundBaseDiff {
		t.Fatal("expected git_diff refresh after WorktreeActionResult")
	}
}

func TestAgentBatchAFailedAttachmentBlocksSendSupportsRetryAndQueueSteerPreserveAttachments(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		as.mu.Unlock()

		cs.uploadAgentAttachmentBytes("spec.txt", "text/plain", []byte("critical design spec"))
		var firstUploadID string
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgUploadFinish {
					firstUploadID = m.UploadID
					break
				}
			}
			if firstUploadID != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if firstUploadID == "" {
			t.Fatalf("preset=%s: timed out waiting for initial upload_finish", preset)
		}

		// Simulate upload failure on the host.
		cs.handleAgentErrorMsg(protocol.AgentMessage{
			Type:     protocol.AgentMsgError,
			UploadID: firstUploadID,
			Error:    "remote disk full",
		})
		snap := cs.agentSnapshot()
		if len(snap.PendingAttachments) != 1 || snap.PendingAttachments[0].ErrorText == "" || !snap.PendingAttachments[0].CanRetry {
			t.Fatalf("preset=%s: expected failed retryable attachment, got %+v", preset, snap.PendingAttachments)
		}

		// Both 12T and N4 views render cleanly with the retry action while failed attachment is staged.
		if preset == PresetIDN4 {
			_ = ui.NewTester(a.renderN4SessionView, 1280, 800)
		} else {
			_ = ui.NewTester(a.sessionView, 1280, 800)
		}

		// Sending MUST be blocked and MUST NOT silently drop the failed attachment!
		clearSent()
		if cs.submitAgentDraft("implement this spec") {
			t.Fatalf("preset=%s: submitAgentDraft must fail while a failed attachment is staged", preset)
		}
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRun {
				t.Fatalf("preset=%s: unexpected AgentMsgRun emitted while attachment failed: %+v", preset, m)
			}
		}
		if len(cs.agentSnapshot().PendingAttachments) != 1 {
			t.Fatalf("preset=%s: failed attachment was silently dropped", preset)
		}

		// Retry attachment -> new UploadID -> ack -> send succeeds with new AttachmentID!
		cs.retryAgentAttachment(firstUploadID)
		var retryUploadID string
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgUploadFinish && m.UploadID != firstUploadID {
					retryUploadID = m.UploadID
					break
				}
			}
			if retryUploadID != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if retryUploadID == "" {
			t.Fatalf("preset=%s: timed out waiting for retried upload_finish", preset)
		}
		cs.handleAgentUploadAck(protocol.AgentMessage{
			Type:     protocol.AgentMsgUploadAck,
			UploadID: retryUploadID,
			Attachment: &protocol.AgentAttachment{
				ID:       "att-retried-1",
				Name:     "spec.txt",
				MimeType: "text/plain",
				Size:     20,
				RelPath:  ".deskpeer-uploads/spec.txt",
			},
		})
		clearSent()
		if !cs.submitAgentDraft("implement this spec") {
			t.Fatalf("preset=%s: submitAgentDraft failed after attachment retry succeeded", preset)
		}
		var run1 protocol.AgentMessage
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRun {
				run1 = m
			}
		}
		if len(run1.AttachmentIDs) != 1 || run1.AttachmentIDs[0] != retryUploadID {
			t.Fatalf("preset=%s: expected retried upload ID %q on Run 1, got %+v", preset, retryUploadID, run1.AttachmentIDs)
		}

		waitForRun := func() protocol.AgentMessage {
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				for _, m := range snapshotSent() {
					if m.Type == protocol.AgentMsgRun {
						return m
					}
				}
				time.Sleep(5 * time.Millisecond)
			}
			return protocol.AgentMessage{}
		}

		// Stage an attachment for Queue while Run 1 is active.
		as.mu.Lock()
		as.pendingAttachments = []*agentPendingAttachment{{
			id: "att-queued-2", name: "followup.png", mimeType: "image/png", size: 128, isImage: true, ready: true,
		}}
		as.mu.Unlock()
		cs.enqueueAgentPrompt("queued follow-up with screenshot")

		clearSent()
		cs.handleAgentStreamEvent(run1.RunID, &protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventTurnDone,
			ExitCode: 0,
		})
		run2 := waitForRun()
		if run2.Prompt != "queued follow-up with screenshot" || len(run2.AttachmentIDs) != 1 || run2.AttachmentIDs[0] != "att-queued-2" {
			t.Fatalf("preset=%s: queued run lost attachments: prompt=%q attIDs=%+v", preset, run2.Prompt, run2.AttachmentIDs)
		}

		// Stage an attachment for Steer while Run 2 is active.
		as.mu.Lock()
		as.pendingAttachments = []*agentPendingAttachment{{
			id: "att-steer-3", name: "redirect.txt", mimeType: "text/plain", size: 64, ready: true,
		}}
		as.mu.Unlock()
		cs.steerAgentPrompt("steer with attachment")

		clearSent()
		cs.handleAgentStreamEvent(run2.RunID, &protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventTurnDone,
			Status:   "cancelled",
			ExitCode: -1,
		})
		run3 := waitForRun()
		if run3.Prompt != "steer with attachment" || len(run3.AttachmentIDs) != 1 || run3.AttachmentIDs[0] != "att-steer-3" {
			t.Fatalf("preset=%s: steered run lost attachments: prompt=%q attIDs=%+v", preset, run3.Prompt, run3.AttachmentIDs)
		}
	}
}

func TestAgentBatchATaskSubscribedDiscardsPriorRunAndIsolatesMismatchedConversation(t *testing.T) {
	_, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()
	as.mu.Lock()
	as.ready.Store(true)
	as.conversationID = "conv-old"
	as.activeRunID = "run-old"
	as.messages = []*agentChatMessage{
		{id: "u-1", runID: "run-old", role: "user", text: "old task prompt"},
		{id: "a-2", runID: "run-old", role: "assistant", text: "old partial answer", streaming: true},
	}
	ck := as.ensureCockpitLocked()
	ck.activeTaskID = "task-old"
	ck.taskSeqs["task-bg"] = 42 // cached seq from task_update while not loaded in chat
	ck.diff = &protocol.AgentGitDiff{Files: []protocol.AgentGitFileDiff{{Path: "proj-a.go"}}}
	as.mu.Unlock()

	clearSent()
	cs.subscribeAgentTask("task-bg")
	var subMsg *protocol.AgentMessage
	for i := range snapshotSent() {
		m := snapshotSent()[i]
		if m.Type == protocol.AgentMsgTaskSubscribe {
			subMsg = &m
			break
		}
	}
	if subMsg == nil || subMsg.SinceSeq != 0 {
		t.Fatalf("expected task_subscribe SinceSeq=0 when task-bg is not loaded in chat, got %+v", subMsg)
	}

	cs.handleTaskSubscribed(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  "task-bg",
		LastSeq: 5,
		Task: &protocol.AgentTaskSummary{
			TaskID:         "task-bg",
			RunID:          "run-bg",
			AgentID:        "agy",
			Cwd:            "/work/proj-b",
			ConversationID: "conv-bg",
			Status:         protocol.AgentTaskStatusRunning,
		},
	})

	// Stale delta from run-old MUST be discarded; delta from run-bg MUST render cleanly without conv-old messages.
	cs.handleAgentStreamEvent("run-old", &protocol.AgentStreamEvent{
		Kind: protocol.AgentEventTextDelta,
		Text: "STALE_FROM_OLD_RUN",
	})
	cs.handleAgentStreamEventWithMeta("task-bg", "run-bg", 6, &protocol.AgentStreamEvent{
		Kind: protocol.AgentEventTextDelta,
		Text: "fresh background output",
	})

	snap := cs.agentSnapshot()
	as.mu.Lock()
	gotRunID := as.activeRunID
	as.mu.Unlock()
	if snap.CurrentCwd != "/work/proj-b" || snap.ConversationID != "conv-bg" || gotRunID != "run-bg" {
		t.Fatalf("unexpected subscribed session state: cwd=%q conv=%q run=%q", snap.CurrentCwd, snap.ConversationID, gotRunID)
	}
	if len(snap.Cockpit.Diff.Files) != 0 {
		t.Fatalf("expected /work/proj-a diff cleared on cross-workspace task subscribe, got %+v", snap.Cockpit.Diff)
	}
	if len(snap.Messages) != 1 || snap.Messages[0].Text != "fresh background output" {
		t.Fatalf("expected clean task-bg message stream without conv-old bleed, got %+v", snap.Messages)
	}
}

func TestAgentBatchAOverviewArtifactsRoutePreviewForImageAndSaveForNonImage(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()

		var savedName string
		var savedBytes []byte
		as.mu.Lock()
		as.ready.Store(true)
		as.overviewOpen = true
		as.overviewExpanded = map[string]bool{
			uibridge.OverviewSectionArtifacts: true,
		}
		as.messages = []*agentChatMessage{{
			id:   "a-1",
			role: "assistant",
			text: "Generated screenshot and patch.",
			artifacts: []uibridge.AgentArtifactState{
				{ID: "art-img", Name: "screen.png", MimeType: "image/png", Size: 64, IsImage: true},
				{ID: "art-patch", Name: "fix.patch", MimeType: "text/x-diff", Size: 18, IsImage: false},
			},
		}}
		as.ensureCockpitLocked().saveArtifactFn = func(name string, data []byte) {
			savedName = name
			savedBytes = append([]byte(nil), data...)
		}
		as.mu.Unlock()

		var tt *ui.Tester
		if preset == PresetIDN4 {
			tt = ui.NewTester(a.renderN4SessionView, 1440, 860)
		} else {
			tt = ui.NewTester(a.sessionView, 1440, 860)
		}

		clickOverviewBtn := func(tester *ui.Tester, label string) {
			info, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok {
				t.Fatalf("preset=%s: Overview RoleButton %q not found", preset, label)
			}
			tester.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
		}

		clickOverviewBtn(tt, "screen.png")
		snap := cs.agentSnapshot()
		if snap.Cockpit.PreviewArtifact == nil || snap.Cockpit.PreviewArtifact.ID != "art-img" {
			t.Fatalf("preset=%s: expected clicking image artifact in Overview to open PreviewArtifact, got %+v", preset, snap.Cockpit.PreviewArtifact)
		}
		cs.closeArtifactPreview()

		clearSent()
		if preset == PresetIDN4 {
			tt = ui.NewTester(a.renderN4SessionView, 1440, 860)
		} else {
			tt = ui.NewTester(a.sessionView, 1440, 860)
		}
		clickOverviewBtn(tt, "fix.patch")
		foundDownload := false
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgDownloadArtifact && m.ArtifactID == "art-patch" {
				foundDownload = true
			}
		}
		if !foundDownload {
			t.Fatalf("preset=%s: expected SaveArtifactLocal to request download_artifact for fix.patch", preset)
		}

		wantPayload := []byte("diff --git a/x b/x")
		cs.handleArtifactMeta(protocol.AgentMessage{
			Type:       protocol.AgentMsgArtifactMeta,
			ArtifactID: "art-patch",
			Artifact: &protocol.AgentArtifact{
				ID:       "art-patch",
				Name:     "fix.patch",
				MimeType: "text/x-diff",
				Size:     int64(len(wantPayload)),
			},
		})
		cs.handleArtifactChunk(protocol.AgentMessage{
			Type:       protocol.AgentMsgArtifactChunk,
			ArtifactID: "art-patch",
			Data:       protocol.EncodeAgentArtifactData(wantPayload),
		})
		cs.handleArtifactDone(protocol.AgentMessage{
			Type:       protocol.AgentMsgArtifactDone,
			ArtifactID: "art-patch",
			Size:       int64(len(wantPayload)),
		})
		if savedName != "fix.patch" || !bytes.Equal(savedBytes, wantPayload) {
			t.Fatalf("preset=%s: expected saveArtifactFn('fix.patch', %q), got (%q, %q)", preset, wantPayload, savedName, savedBytes)
		}
	}
}

func TestAgentBatchANonVideoSessionSkipsDisplayMonitorDiagnosticsEvenWhenDiagOpen(t *testing.T) {
	a, cs, _, _ := setupBatchAAgentFixture(t, PresetIDN4)
	cs.diagnosticsOpen.Store(true)

	var st uibridge.SessionState
	_ = ui.NewTester(func(c *ui.Context) {
		st = a.buildN4SessionState(c, cs, sessionStageStatus{})
		a.renderN4SessionView(c)
	}, 1280, 760)
	if !st.Agent.Active {
		t.Fatal("expected st.Agent.Active = true")
	}
	if st.Diagnostics.PathLabel != "P2P" {
		t.Fatalf("expected PathLabel=P2P populated in Agent mode, got %+v", st.Diagnostics)
	}
	if st.Diagnostics.Open || st.Diagnostics.RefreshLabel != "" || st.Diagnostics.CodecLabel != "" || st.Diagnostics.DecodeMode != "" {
		t.Fatalf("expected non-video Agent session not to populate display/video diagnostics: %+v", st.Diagnostics)
	}
}
