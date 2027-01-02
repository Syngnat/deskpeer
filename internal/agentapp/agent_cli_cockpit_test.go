package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

type fakeSnapshotBackend struct {
	img image.Image
	err error
}

func (f fakeSnapshotBackend) Monitors() []capture.Monitor { return nil }
func (f fakeSnapshotBackend) Capture(_ context.Context, monitorID int) (capture.Frame, error) {
	if f.err != nil {
		return capture.Frame{}, f.err
	}
	return capture.Frame{MonitorID: monitorID, Image: f.img, CapturedAt: time.Now()}, nil
}

func newTestCockpitAgentSession(t *testing.T, realDir string, guest bool) (*agent, *liveSession, func() []protocol.AgentMessage) {
	t.Helper()
	tmpCfg := t.TempDir()
	policyPath := filepath.Join(tmpCfg, "agent-cli-policy.json")
	histPath := filepath.Join(tmpCfg, "agent-cli-sessions.json")
	pol := agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{realDir},
		Agents: []agentcli.AgentConfig{
			{ID: "codex", Kind: agentcli.KindCodex, Enabled: true},
			{ID: "claude", Kind: agentcli.KindClaude, Enabled: true},
		},
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: histPath,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{
				{ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: "/usr/bin/codex", Enabled: true, Available: true, SupportsStream: true, SupportsPTY: true, Modes: []string{"accept-edits", "plan"}},
				{ID: "claude", Name: "Claude", Kind: agentcli.KindClaude, BinaryPath: "/usr/bin/claude", Enabled: true, Available: true, SupportsStream: true, SupportsPTY: true, Modes: []string{"accept-edits", "plan"}},
			}
		},
	}
	ctrlID := "ctrl-owner"
	if guest {
		ctrlID = "guest-1"
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(ag.shutdownAgentTaskManager)
	ls := &liveSession{
		agent:        ag,
		id:           "sess-" + protocol.NewID()[:8],
		controllerID: ctrlID,
		trusted:      !guest,
		headless:     true,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	var sent []protocol.AgentMessage
	// Override send via test hook? Wait: liveSession.sendAgentMsg writes to DataChannelAgent.
	// Let's check if agent_cli_session_test uses a test hook or real DataChannel!
	_ = sent
	return ag, ls, nil
}

func TestAgentTaskManagerPersistenceAndReplay(t *testing.T) {
	tmp := t.TempDir()
	persistPath := filepath.Join(tmp, "agent-cli-tasks.json")
	mgr := newAgentTaskManager(persistPath)
	defer mgr.Shutdown()

	task, ctx, err := mgr.CreateTask(
		context.Background(),
		"task-1",
		"",
		"codex",
		"Codex",
		tmp,
		"conv-1",
		"Fix bug",
		"accept-edits",
		protocol.AgentApprovalPolicyBalanced,
		"sess-A",
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	_ = ctx

	task.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-1"})
	task.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Working..."})
	task.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, Status: "completed", CheckpointID: "cp-task-1", ChangedFiles: 1})
	task.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)

	// External guest in sess-B must NOT see owner's task-1.
	if got := mgr.ListForSession("sess-B", true); len(got) != 0 {
		t.Fatalf("external guest saw owner tasks: %+v", got)
	}
	if got := mgr.ListForSession("sess-B", false); len(got) != 1 || got[0].TaskID != "task-1" {
		t.Fatalf("owner did not see task-1: %+v", got)
	}

	// Detach sess-A and subscribe from sess-B with since_seq=1 -> replays seq 2 and 3.
	mgr.DetachSession("sess-A")
	var replayed []protocol.AgentMessage
	sum, missed, truncated := task.AttachSubscriber("sess-B", 1, true, func(m protocol.AgentMessage) {
		replayed = append(replayed, m)
	})
	if truncated || sum.LastSeq != 3 || len(missed) != 2 {
		t.Fatalf("unexpected subscribe state: sum=%+v missed=%d truncated=%v", sum, len(missed), truncated)
	}
	if missed[0].seq != 2 || missed[1].seq != 3 {
		t.Fatalf("unexpected missed seqs: %d, %d", missed[0].seq, missed[1].seq)
	}

	// Verify DeleteTask removes task.
	if err := mgr.DeleteTask("task-1", "sess-B", false); err != nil {
		t.Fatalf("DeleteTask failed: %v", err)
	}
	if len(mgr.ListForSession("sess-B", false)) != 0 {
		t.Fatal("task-1 should be deleted")
	}
}

func TestCockpitSnapshotAndArtifactValidation(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, ls, _ := newTestCockpitAgentSession(t, realDir, false)
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 1600; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 60, B: 90, A: 255})
		}
	}
	scaled := downscaleImageWidth(img, 1280)
	if scaled.Bounds().Dx() != 1280 || scaled.Bounds().Dy() != 720 {
		t.Fatalf("unexpected scaled dims: %v", scaled.Bounds())
	}

	staged, err := ls.stageGeneratedAttachment(realDir, "snap-123", "snap.jpg", "image/jpeg", []byte("jpegdata"))
	if err != nil {
		t.Fatalf("stageGeneratedAttachment failed: %v", err)
	}
	got, ok := ls.lookupStagedAttachment("snap-123", realDir)
	if !ok || got.RelPath != staged.RelPath {
		t.Fatalf("lookupStagedAttachment failed: ok=%v got=%+v", ok, got)
	}
}

func TestEscalationInitialCwdValidationAndApproval(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := validateEscalationDir(realDir)
	if err != nil || got != realDir {
		t.Fatalf("validateEscalationDir = (%q, %v), want %q", got, err, realDir)
	}
	if _, err := validateEscalationDir(filepath.Join(realDir, "does-not-exist")); err == nil {
		t.Fatal("expected error for non-existent escalation dir")
	}

	// Verify FSMessage hello preserves Path for escalation.
	msg := filetransfer.FSMessage{
		Type: filetransfer.FSMsgHello,
		OK:   true,
		Path: realDir,
		Roots: []filetransfer.FSRoot{
			{ID: "workspace", Label: filepath.Base(realDir), Path: realDir, Kind: "quick"},
		},
	}
	wire, err := filetransfer.EncodeFSMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded filetransfer.FSMessage
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Path != realDir || len(decoded.Roots) != 1 || decoded.Roots[0].ID != "workspace" {
		t.Fatalf("unexpected FSMessage escalation hello: %+v", decoded)
	}
}

func TestCockpitGitDiffAndCheckpointViaAgentCLI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	cleanGitEnv := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			key, _, _ := strings.Cut(kv, "=")
			switch strings.ToUpper(key) {
			case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
				"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
				"GIT_PREFIX", "GIT_SUPER_PREFIX", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT":
				continue
			}
			out = append(out, kv)
		}
		return out
	}()
	runTestGit := func(args ...string) ([]byte, error) {
		c := exec.Command("git", append([]string{"-C", realDir}, args...)...)
		c.Env = cleanGitEnv
		return c.CombinedOutput()
	}
	if out, err := runTestGit("init"); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	_, _ = runTestGit("config", "user.email", "a@b.c")
	_, _ = runTestGit("config", "user.name", "A")
	if err := os.WriteFile(filepath.Join(realDir, "hello.txt"), []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = runTestGit("add", "hello.txt")
	_, _ = runTestGit("commit", "-m", "init")

	cp, err := agentcli.CreateGitCheckpoint(context.Background(), realDir, "cp-test")
	if err != nil || cp == nil {
		t.Fatalf("CreateGitCheckpoint = (%v, %v)", cp, err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "hello.txt"), []byte("v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := agentcli.GitDiff(context.Background(), realDir, "")
	if err != nil || diff.TotalFiles != 1 {
		t.Fatalf("GitDiff = (%+v, %v)", diff, err)
	}
	rb, err := agentcli.RollbackGitCheckpoint(context.Background(), cp)
	if err != nil || len(rb.RestoredFiles) != 1 {
		t.Fatalf("RollbackGitCheckpoint = (%+v, %v)", rb, err)
	}
	b, _ := os.ReadFile(filepath.Join(realDir, "hello.txt"))
	if !strings.Contains(string(b), "v1") {
		t.Fatalf("expected v1 after rollback, got %q", b)
	}
}

func TestAgentTaskSurvivesDisconnectAndSessionAllowPersists(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ag, ls, _ := newTestCockpitAgentSession(t, realDir, false)
	mgr := ag.ensureAgentTaskManager()

	task1, task1Ctx, err := mgr.CreateTask(
		ag.backgroundContext(), "t-survive", "", "codex", "Codex", realDir, "", "Task 1", "accept-edits",
		protocol.AgentApprovalPolicyBalanced, ls.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = task1.AttachSubscriber(ls.id, 0, true, ls.makeTaskSender())

	// Simulate WebRTC DataChannel disconnect: trusted owner task must remain active!
	ls.stopAgentCLI()
	if task1Ctx.Err() != nil {
		t.Fatalf("trusted owner task was cancelled on disconnect: %v", task1Ctx.Err())
	}

	// Task continues emitting while disconnected; new session subscribes with since_seq=0.
	task1.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "after disconnect"})
	_, missed, _ := task1.AttachSubscriber("sess-reconnected", 0, true, nil)
	if len(missed) != 1 || missed[0].event.Text != "after disconnect" {
		t.Fatalf("expected missed event after reconnect, got %+v", missed)
	}

	// allow_session on task1 must auto-allow matching reason on task2 in the same session.
	apr1 := protocol.AgentApprovalRequest{ID: "apr-s1", Action: "agent_run", Title: "Force push", Reason: "force_push"}
	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _, _ = mgr.ResolveApproval("apr-s1", protocol.AgentApprovalAllowSession, ls.id, false)
	}()
	if dec, err := task1.broker.Request(context.Background(), apr1, nil); err != nil || dec != protocol.AgentApprovalAllowSession {
		t.Fatalf("task1 approval = (%q, %v)", dec, err)
	}

	task2, _, err := mgr.CreateTask(
		ag.backgroundContext(), "t-2", "", "codex", "Codex", realDir, "", "Task 2", "accept-edits",
		protocol.AgentApprovalPolicyBalanced, ls.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	apr2 := protocol.AgentApprovalRequest{ID: "apr-s2", Action: "agent_run", Title: "Force push", Reason: "force_push"}
	if dec, err := task2.broker.Request(context.Background(), apr2, nil); err != nil || dec != protocol.AgentApprovalAllowSession {
		t.Fatalf("task2 expected cached allow_session, got (%q, %v)", dec, err)
	}
}

func TestGuestIsolationForCheckpointsAndArtifactsAndOutputCollection(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ag, ownerSess, _ := newTestCockpitAgentSession(t, realDir, false)
	mgr := ag.ensureAgentTaskManager()

	// Output artifact collection registers artID and filters .deskpeer-attachments.
	if err := os.WriteFile(filepath.Join(realDir, "report.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	cp := &agentcli.GitCheckpoint{
		ID:               "cp-owner",
		Cwd:              realDir,
		OwnerSessionID:   ownerSess.id,
		ExternalGuest:    false,
		PreTurnUntracked: map[string]struct{}{},
	}
	mgr.checkpoints.Put(cp)
	artifacts := collectTurnOutputArtifacts(mgr, realDir, cp, protocol.AgentGitDiff{
		IsGitRepo: true,
		Files: []protocol.AgentGitFileDiff{
			{Path: "report.png", Status: "?"},
			{Path: ".deskpeer-attachments/snap.jpg", Status: "?"},
		},
	}, ownerSess.id, false)
	if len(artifacts) != 1 || artifacts[0].RelPath != "report.png" {
		t.Fatalf("unexpected collected output artifacts: %+v", artifacts)
	}
	if rel, ok := mgr.LookupArtifact(artifacts[0].ID, realDir, ownerSess.id, false); !ok || rel != "report.png" {
		t.Fatalf("owner LookupArtifact failed: ok=%v rel=%q", ok, rel)
	}
	// External guest cannot look up owner's artifact_id or checkpoint.
	if _, ok := mgr.LookupArtifact(artifacts[0].ID, realDir, "sess-guest", true); ok {
		t.Fatal("external guest must not access owner artifact_id")
	}
	gotCP, ok := mgr.checkpoints.Get("cp-owner")
	if !ok || gotCP.OwnerSessionID != ownerSess.id || gotCP.ExternalGuest {
		t.Fatalf("unexpected checkpoint ownership metadata: %+v", gotCP)
	}
}

func TestAgentInteractiveApprovalOptionAndQuestionDataChannelFlow(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ag, ownerSess, _ := newTestCockpitAgentSession(t, realDir, false)
	mgr := ag.ensureAgentTaskManager()

	task, _, err := mgr.CreateTask(
		ag.backgroundContext(), "t-interactive-1", "", "agy", "Antigravity", realDir, "", "Interactive turn", "plan",
		protocol.AgentApprovalPolicyBalanced, ownerSess.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	var sentMu sync.Mutex
	var sentMsgs []protocol.AgentMessage
	_, _, _ = task.AttachSubscriber(ownerSess.id, 0, true, func(m protocol.AgentMessage) {
		sentMu.Lock()
		sentMsgs = append(sentMsgs, m)
		sentMu.Unlock()
	})
	sent := func() []protocol.AgentMessage {
		sentMu.Lock()
		defer sentMu.Unlock()
		return append([]protocol.AgentMessage(nil), sentMsgs...)
	}

	// 1. Interactive approval with CLI options and allow_always + option_id
	apReq := protocol.AgentApprovalRequest{
		ID:       "apr-cli-1",
		Action:   "run_command",
		ToolName: "run_command",
		Title:    "Run shell command",
		Detail:   "sc.exe query DeskPeerService",
		Risk:     protocol.AgentRiskMedium,
		Options: []protocol.AgentApprovalOption{
			{ID: "opt-1", Label: "Yes, run command", Decision: protocol.AgentApprovalAllowOnce},
			{ID: "opt-3", Label: "Yes, always allow", Decision: protocol.AgentApprovalAllowAlways},
		},
	}
	apDone := make(chan struct{})
	var gotDec, gotOpt string
	var gotApErr error
	go func() {
		gotDec, gotOpt, gotApErr = task.RequestInteractiveApproval(context.Background(), mgr, apReq)
		close(apDone)
	}()

	taskSnap := func() protocol.AgentTaskSummary {
		task.mu.Lock()
		defer task.mu.Unlock()
		return task.summary
	}

	// Wait until pending approval is visible in snapshot
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := taskSnap()
		if snap.Status == protocol.AgentTaskStatusAwaitingApproval && snap.PendingApproval != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap := taskSnap(); snap.Status != protocol.AgentTaskStatusAwaitingApproval || snap.PendingApproval == nil || len(snap.PendingApproval.Options) != 2 {
		t.Fatalf("expected awaiting_approval with 2 options, got %+v", snap)
	}

	ownerSess.handleAgentApprovalDecision(protocol.AgentMessage{
		Type:       protocol.AgentMsgApprovalDecision,
		RequestID:  "req-ap-opt",
		TaskID:     "t-interactive-1",
		RunID:      "t-interactive-1",
		ApprovalID: "apr-cli-1",
		Decision:   protocol.AgentApprovalAllowAlways,
		OptionID:   "opt-3",
	})
	<-apDone
	if gotApErr != nil || gotDec != protocol.AgentApprovalAllowAlways || gotOpt != "opt-3" {
		t.Fatalf("RequestInteractiveApproval = (%q, %q, %v)", gotDec, gotOpt, gotApErr)
	}
	if snap := taskSnap(); snap.Status != protocol.AgentTaskStatusRunning || snap.PendingApproval != nil {
		t.Fatalf("expected task running with nil pending approval after resolve, got %+v", snap)
	}

	// 2. Interactive question with guest isolation + owner submit
	qReq := protocol.AgentQuestionRequest{
		ID:    "q-cli-1",
		Title: "Select target",
		Questions: []protocol.AgentQuestionItem{
			{
				ID:       "env",
				Header:   "Target",
				Question: "Which environment?",
				Options: []protocol.AgentQuestionChoice{
					{ID: "staging", Label: "Staging", Recommended: true},
					{ID: "prod", Label: "Prod"},
				},
			},
		},
	}
	qDone := make(chan struct{})
	var gotAns []protocol.AgentQuestionAnswerItem
	var gotQCancelled bool
	var gotQErr error
	go func() {
		gotAns, gotQCancelled, gotQErr = task.RequestInteractiveQuestion(context.Background(), mgr, qReq)
		close(qDone)
	}()

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := taskSnap()
		if snap.Status == protocol.AgentTaskStatusAwaitingInput && snap.PendingQuestion != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap := taskSnap(); snap.Status != protocol.AgentTaskStatusAwaitingInput || snap.PendingQuestion == nil || snap.PendingQuestion.ID != "q-cli-1" {
		t.Fatalf("expected awaiting_input with pending question, got %+v", snap)
	}

	// External guest session must be rejected from answering owner's question
	if _, _, err := mgr.ResolveQuestion("q-cli-1", []protocol.AgentQuestionAnswerItem{{QuestionID: "env", Selected: []string{"prod"}}}, false, "sess-guest", true); err == nil {
		t.Fatal("external guest must not resolve owner's pending question")
	}

	ownerSess.handleAgentQuestionAnswer(protocol.AgentMessage{
		Type:       protocol.AgentMsgQuestionAnswer,
		RequestID:  "req-q-1",
		TaskID:     "t-interactive-1",
		RunID:      "t-interactive-1",
		QuestionID: "q-cli-1",
		Answers: []protocol.AgentQuestionAnswerItem{
			{QuestionID: "env", Selected: []string{"staging"}},
		},
	})
	<-qDone
	if gotQErr != nil || gotQCancelled || len(gotAns) != 1 || gotAns[0].QuestionID != "env" || len(gotAns[0].Selected) != 1 || gotAns[0].Selected[0] != "staging" {
		t.Fatalf("RequestInteractiveQuestion = (%+v, cancelled=%v, %v)", gotAns, gotQCancelled, gotQErr)
	}
	if snap := taskSnap(); snap.Status != protocol.AgentTaskStatusRunning || snap.PendingQuestion != nil {
		t.Fatalf("expected task running with nil pending question after submit, got %+v", snap)
	}

	// Verify approval_request, approval_resolved, question_request, question_resolved were emitted over DataChannel
	var sawApReq, sawApRes, sawQReq, sawQRes bool
	for _, msg := range sent() {
		if msg.Type != protocol.AgentMsgEvent || msg.Event == nil {
			continue
		}
		switch msg.Event.Kind {
		case protocol.AgentEventApprovalRequest:
			if msg.Event.Approval != nil && len(msg.Event.Approval.Options) == 2 {
				sawApReq = true
			}
		case protocol.AgentEventApprovalResolved:
			if msg.Event.Approval != nil && msg.Event.Approval.OptionID == "opt-3" && msg.Event.Approval.Decision == protocol.AgentApprovalAllowAlways {
				sawApRes = true
			}
		case protocol.AgentEventQuestionRequest:
			if msg.Event.Question != nil && msg.Event.Question.ID == "q-cli-1" {
				sawQReq = true
			}
		case protocol.AgentEventQuestionResolved:
			if msg.Event.Question != nil && msg.Event.Question.Status == protocol.AgentQuestionStatusSubmitted {
				sawQRes = true
			}
		}
	}
	if !sawApReq || !sawApRes || !sawQReq || !sawQRes {
		t.Fatalf("missing interactive events on DataChannel: apReq=%v apRes=%v qReq=%v qRes=%v", sawApReq, sawApRes, sawQReq, sawQRes)
	}

	// 3. Cancel flow
	qCancelDone := make(chan error, 1)
	go func() {
		_, _, qErr := task.RequestInteractiveQuestion(context.Background(), mgr, protocol.AgentQuestionRequest{
			ID:        "q-cli-cancel",
			Questions: []protocol.AgentQuestionItem{{ID: "c1", Question: "Proceed?"}},
		})
		qCancelDone <- qErr
	}()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap := taskSnap(); snap.PendingQuestion != nil && snap.PendingQuestion.ID == "q-cli-cancel" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ownerSess.handleAgentQuestionAnswer(protocol.AgentMessage{
		Type:       protocol.AgentMsgQuestionAnswer,
		RequestID:  "req-q-cancel",
		TaskID:     "t-interactive-1",
		RunID:      "t-interactive-1",
		QuestionID: "q-cli-cancel",
		Cancelled:  true,
	})
	if err := <-qCancelDone; !errors.Is(err, agentcli.ErrQuestionCancelled) {
		t.Fatalf("expected ErrQuestionCancelled, got %v", err)
	}
}

func TestAgentAutoApprovePolicyHelperSkipsPromptForAutoModeAndSafeAuto(t *testing.T) {
	reqMed := protocol.AgentApprovalRequest{
		ID:       "ap-med",
		Action:   "cli_permission",
		ToolName: "commandExecution",
		Title:    "Run shell command",
		Detail:   "Get-Content mygo.json",
		Risk:     protocol.AgentRiskMedium,
		Options: []protocol.AgentApprovalOption{
			{ID: "accept", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
			{ID: "decline", Label: "Deny", Decision: protocol.AgentApprovalDeny},
		},
	}
	if !agentcli.ShouldAutoApproveInteractiveRequest("approve-for-me", protocol.AgentApprovalPolicyBalanced, reqMed) {
		t.Fatal("expected approve-for-me to auto-approve medium cli_permission")
	}
	if !agentcli.ShouldAutoApproveInteractiveRequest("full-auto", protocol.AgentApprovalPolicyBalanced, reqMed) {
		t.Fatal("expected full-auto to auto-approve medium cli_permission")
	}
	if !agentcli.ShouldAutoApproveInteractiveRequest("workspace-write", protocol.AgentApprovalPolicySafeAuto, reqMed) {
		t.Fatal("expected safe_auto policy to auto-approve medium cli_permission")
	}
	if agentcli.ShouldAutoApproveInteractiveRequest("workspace-write", protocol.AgentApprovalPolicyBalanced, reqMed) {
		t.Fatal("expected workspace-write + balanced to require manual approval")
	}
	reqHigh := reqMed
	reqHigh.Risk = protocol.AgentRiskHigh
	if agentcli.ShouldAutoApproveInteractiveRequest("approve-for-me", protocol.AgentApprovalPolicySafeAuto, reqHigh) {
		t.Fatal("expected high-risk cli_permission to require manual approval even under auto-approve")
	}
}

func TestAgentTaskManagerRejectsDuplicateActiveConversationAcrossReconnects(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ag, ls, _ := newTestCockpitAgentSession(t, realDir, false)
	mgr := ag.ensureAgentTaskManager()

	task1, _, err := mgr.CreateTask(
		ag.backgroundContext(), "t-conv-1", "", "codex", "Codex", realDir, "01a2ba58-57af-7903-a52d-766a2a0ad706", "Turn 1", "approve-for-me",
		protocol.AgentApprovalPolicyBalanced, ls.id, false,
	)
	if err != nil {
		t.Fatalf("first CreateTask failed: %v", err)
	}

	// Simulate another WebRTC session attempting to resume the SAME active Codex conversation.
	if _, _, dupErr := mgr.CreateTask(
		ag.backgroundContext(), "t-conv-2", "", "codex", "Codex", realDir, "01a2ba58-57af-7903-a52d-766a2a0ad706", "Turn 2", "approve-for-me",
		protocol.AgentApprovalPolicyBalanced, "sess-reconnected-2", false,
	); !errors.Is(dupErr, errAgentConversationBusy) {
		t.Fatalf("expected errAgentConversationBusy for concurrent same-conversation run, got %v", dupErr)
	}

	// Parallel tasks on a different conversation or new chat (empty convID) must still succeed.
	if _, _, diffErr := mgr.CreateTask(
		ag.backgroundContext(), "t-conv-other", "", "codex", "Codex", realDir, "01a2ba58-other", "Other chat", "approve-for-me",
		protocol.AgentApprovalPolicyBalanced, "sess-reconnected-2", false,
	); diffErr != nil {
		t.Fatalf("different conversation should be allowed in parallel: %v", diffErr)
	}
	if _, _, emptyErr := mgr.CreateTask(
		ag.backgroundContext(), "t-conv-new", "", "codex", "Codex", realDir, "", "New chat", "approve-for-me",
		protocol.AgentApprovalPolicyBalanced, "sess-reconnected-2", false,
	); emptyErr != nil {
		t.Fatalf("new chat with empty convID should be allowed in parallel: %v", emptyErr)
	}

	// Once task1 finishes, reusing that conversationID succeeds again.
	task1.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	if _, _, afterErr := mgr.CreateTask(
		ag.backgroundContext(), "t-conv-3", "", "codex", "Codex", realDir, "01a2ba58-57af-7903-a52d-766a2a0ad706", "Turn 3", "approve-for-me",
		protocol.AgentApprovalPolicyBalanced, "sess-reconnected-2", false,
	); afterErr != nil {
		t.Fatalf("expected reuse after completion to succeed, got %v", afterErr)
	}
}
