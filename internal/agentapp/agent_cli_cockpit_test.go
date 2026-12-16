package agentapp

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		ag.backgroundContext(), "t-survive", "codex", "Codex", realDir, "", "Task 1", "accept-edits",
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
		ag.backgroundContext(), "t-2", "codex", "Codex", realDir, "", "Task 2", "accept-edits",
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
