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
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentBatchBGitInRootsWiringAndMonorepoContainment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repoRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	subPkg := filepath.Join(repoRoot, "packages", "subapp")
	otherPkg := filepath.Join(repoRoot, "packages", "secret")
	if err := os.MkdirAll(subPkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherPkg, 0o755); err != nil {
		t.Fatal(err)
	}

	cleanEnv := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			if shouldDropGitEnvInTest(k) {
				continue
			}
			out = append(out, kv)
		}
		return out
	}()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoRoot}, args...)...)
		cmd.Env = cleanEnv
		if out, gErr := cmd.CombinedOutput(); gErr != nil {
			t.Fatalf("git %v: %v\n%s", args, gErr, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@deskpeer.local")
	runGit("config", "user.name", "Test")
	subFile := filepath.Join(subPkg, "hello.txt")
	secretFile := filepath.Join(otherPkg, "secret.txt")
	if err := os.WriteFile(subFile, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte("top-secret-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "init")

	if err := os.WriteFile(subFile, []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte("top-secret-v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{subPkg},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{agentPolicyPath: policyPath, agentHistoryPath: filepath.Join(t.TempDir(), "sessions.json")}
	t.Cleanup(ag.shutdownAgentTaskManager)

	// Constrained session with AllowedRoots=[subPkg] MUST only see subPkg in git_status & git_diff!
	constrained, drainConstrained := newCapturedSession(ag, "sess-sub", "ctrl-att-1", false, false)
	t.Cleanup(constrained.cancel)

	constrained.handleAgentGitStatus(protocol.AgentMessage{Type: protocol.AgentMsgGitStatus, RequestID: "gs-1", Cwd: subPkg})
	msgs := drainConstrained()
	if len(msgs) != 1 || msgs[0].GitStatus == nil {
		t.Fatalf("expected git_status_result, got %+v", msgs)
	}
	for _, mod := range msgs[0].GitStatus.ModifiedFiles {
		if strings.Contains(mod, "secret") {
			t.Fatalf("monorepo sibling path leaked in git_status: %v", msgs[0].GitStatus.ModifiedFiles)
		}
	}
	if len(msgs[0].GitStatus.ModifiedFiles) != 1 || msgs[0].GitStatus.ModifiedFiles[0] != "hello.txt" {
		t.Fatalf("expected subdir-relative ['hello.txt'], got %v", msgs[0].GitStatus.ModifiedFiles)
	}

	constrained.handleAgentGitDiff(protocol.AgentMessage{Type: protocol.AgentMsgGitDiff, RequestID: "gd-1", Cwd: subPkg})
	msgs = drainConstrained()
	if len(msgs) != 1 || msgs[0].GitDiff == nil || len(msgs[0].GitDiff.Files) != 1 || msgs[0].GitDiff.Files[0].Path != "hello.txt" {
		t.Fatalf("expected subdir-relative git_diff ['hello.txt'], got %+v", msgs)
	}

	// Verify GitCommitInRoots rejects repo-wide commit when repoRoot is outside AllowedRoots=[subPkg].
	if _, commitErr := agentcli.GitCommitInRoots(context.Background(), subPkg, "try commit", []string{subPkg}); commitErr == nil {
		t.Fatal("expected GitCommitInRoots to reject repo-wide commit when repo toplevel is outside AllowedRoots")
	}
	if _, coErr := agentcli.GitCheckoutBranchInRoots(context.Background(), subPkg, "feat-escape", true, []string{subPkg}); coErr == nil {
		t.Fatal("expected GitCheckoutBranchInRoots to reject repo-wide checkout when repo toplevel is outside AllowedRoots")
	}
}

func shouldDropGitEnvInTest(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if strings.HasPrefix(upper, "GIT_CONFIG") {
		return true
	}
	switch upper {
	case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_PREFIX", "GIT_SUPER_PREFIX":
		return true
	default:
		return false
	}
}

func TestAgentBatchBQueueSteerSequentialRunAndSubscribeReplayOrdering(t *testing.T) {
	// 1. SubscribeAndReplay MUST deliver task_subscribed -> replay(1..N) BEFORE any concurrent live(N+1..M) events.
	tmp := t.TempDir()
	mgr := newAgentTaskManager(filepath.Join(tmp, "agent-cli-tasks.json"))
	defer mgr.Shutdown()

	hugeToolOut := strings.Repeat("输出行-UTF8-", 1200)
	hugeErr := strings.Repeat("错误详情-", 400)

	task, _, err := mgr.CreateTask(
		context.Background(), "sub-race-task", "sub-race-run", agentcli.KindCodex, "Codex",
		tmp, "conv-sub", "Replay order test", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		"sess-owner-1", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:       protocol.AgentEventToolEnd,
			ToolName:   "Bash",
			ToolOutput: hugeToolOut,
		})
	}

	var receivedMu sync.Mutex
	var received []protocol.AgentMessage
	replayEntered := make(chan struct{})
	allowReplayContinue := make(chan struct{})
	var pauseOnce sync.Once

	// Launch concurrent live event emitter while SubscribeAndReplay is mid-flush!
	emitterDone := make(chan struct{})
	go func() {
		defer close(emitterDone)
		<-replayEntered
		for i := 0; i < 5; i++ {
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventTextDelta,
				Text: "live-chunk",
			})
		}
	}()

	go func() {
		<-replayEntered
		// Let EmitEvent contend on sub.deliverMu before releasing replay flush.
		time.Sleep(15 * time.Millisecond)
		close(allowReplayContinue)
	}()

	task.SubscribeAndReplay("sess-sub-client", "req-sub-1", 0, true, func() bool { return false }, func(m protocol.AgentMessage) {
		if m.Type == protocol.AgentMsgTaskSubscribed {
			pauseOnce.Do(func() {
				close(replayEntered)
				<-allowReplayContinue
			})
		}
		receivedMu.Lock()
		received = append(received, m)
		receivedMu.Unlock()
	})
	<-emitterDone

	receivedMu.Lock()
	gotFrames := append([]protocol.AgentMessage(nil), received...)
	receivedMu.Unlock()

	if len(gotFrames) != 11 {
		t.Fatalf("expected 1 task_subscribed + 5 replay + 5 live = 11 frames, got %d", len(gotFrames))
	}
	if gotFrames[0].Type != protocol.AgentMsgTaskSubscribed {
		t.Fatalf("first frame must be task_subscribed, got %s", gotFrames[0].Type)
	}
	var prevSeq int64
	for i := 1; i < len(gotFrames); i++ {
		f := gotFrames[i]
		if f.Seq != prevSeq+1 {
			t.Fatalf("out-of-order or duplicate event seq at frame %d: got seq=%d replay=%v, prevSeq=%d", i, f.Seq, f.Replay, prevSeq)
		}
		wantReplay := f.Seq <= 5
		if f.Replay != wantReplay {
			t.Fatalf("frame seq=%d replay=%v, want %v", f.Seq, f.Replay, wantReplay)
		}
		prevSeq = f.Seq
	}

	// 2. DetachSession + terminal UpdateStatus: prunes sessionAllows, compacts replay ToolOutput, and clamps Error to <= 1 KiB valid UTF-8.
	mgr.DetachSession("sess-owner-1")
	// While task is still running, sessionAllows["sess-owner-1"] stays alive for its broker.
	mgr.mu.Lock()
	_, aliveWhileRunning := mgr.sessionAllows["sess-owner-1"]
	mgr.mu.Unlock()
	if !aliveWhileRunning {
		t.Fatal("expected sessionAllows to remain while detached task is still active")
	}

	task.UpdateStatus(mgr, protocol.AgentTaskStatusError, hugeErr, nil)
	mgr.mu.Lock()
	_, aliveAfterDone := mgr.sessionAllows["sess-owner-1"]
	mgr.mu.Unlock()
	if aliveAfterDone {
		t.Fatal("expected detached sessionAllows entry to be pruned once task finished")
	}

	sum, compactedReplay, _ := task.AttachSubscriber("sess-verify", 0, false, nil)
	if len(sum.Error) > maxTaskErrorSummaryBytes || !utf8.ValidString(sum.Error) {
		t.Fatalf("task summary Error not clamped to valid <=1KiB UTF-8: len=%d valid=%v", len(sum.Error), utf8.ValidString(sum.Error))
	}
	for _, ev := range compactedReplay {
		if len(ev.event.ToolOutput) > maxFinishedReplayToolBytes || !utf8.ValidString(ev.event.ToolOutput) {
			t.Fatalf("finished task replay ToolOutput not compacted: len=%d", len(ev.event.ToolOutput))
		}
	}

	// 3. CancelTask marks task cancelling so immediate Steer CreateTask on the same ConversationID does NOT fail with errAgentConversationBusy!
	tSteer1, tSteer1Ctx, err := mgr.CreateTask(
		context.Background(), "steer-1", "steer-1", agentcli.KindCodex, "Codex",
		tmp, "conv-steer-same", "Turn 1", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		"sess-steer", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	// Before CancelTask, same convID MUST fail with errAgentConversationBusy.
	if _, _, busyErr := mgr.CreateTask(
		context.Background(), "steer-2", "steer-2", agentcli.KindCodex, "Codex",
		tmp, "conv-steer-same", "Turn 2", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		"sess-steer", false,
	); busyErr != errAgentConversationBusy {
		t.Fatalf("expected errAgentConversationBusy before cancel, got %v", busyErr)
	}
	// Now cancel steer-1 (simulating Steer before steer-1 goroutine calls UpdateStatus):
	if _, cErr := mgr.CancelTask("steer-1", "sess-steer", false); cErr != nil || tSteer1Ctx.Err() == nil {
		t.Fatalf("CancelTask failed: err=%v ctxErr=%v", cErr, tSteer1Ctx.Err())
	}
	// Immediate Steer CreateTask on "conv-steer-same" MUST succeed even before tSteer1 calls UpdateStatus!
	tSteer2, _, steerErr := mgr.CreateTask(
		context.Background(), "steer-2", "steer-2", agentcli.KindCodex, "Codex",
		tmp, "conv-steer-same", "Steer Turn 2", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		"sess-steer", false,
	)
	if steerErr != nil {
		t.Fatalf("Steer CreateTask immediately after CancelTask failed: %v", steerErr)
	}
	tSteer1.UpdateStatus(mgr, protocol.AgentTaskStatusCancelled, "", nil)
	tSteer2.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)

	// 4. End-to-end Queue drain race: when turn_done is delivered, s.agentRunInFlight MUST ALREADY be false and task status MUST ALREADY be terminal!
	wsDir, _ := filepath.EvalSymlinks(t.TempDir())
	polPath := filepath.Join(t.TempDir(), "policy.json")
	_ = agentcli.SavePolicy(polPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	})
	ag := &agent{
		agentPolicyPath:  polPath,
		agentHistoryPath: filepath.Join(t.TempDir(), "history.json"),
		agentNativeHome:  wsDir,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: "custom-echo", Name: "Echo", Kind: agentcli.KindCustom,
				Custom:     true,
				CustomMode: agentcli.CustomModePromptFlag,
				BinaryPath: os.Args[0],
				PromptArgs: []string{"-test.run=^$", "{{prompt}}"},
				Available:  true, Enabled: true, SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var followUpAcquireOK atomic.Bool
	var followUpTaskOK atomic.Bool
	var turnDoneSeen atomic.Bool

	ls := &liveSession{
		agent:       ag,
		id:          "sess-queue-race",
		trusted:     true,
		headless:    true,
		agentOnly:   true,
		permissions: protocol.AgentOnlyPermissions(),
		ctx:         ctx,
		cancel:      cancel,
		done:        make(chan struct{}),
	}
	ls.agentSendTestFn = func(m protocol.AgentMessage) {
		if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone && m.RunID == "q-run-1" {
			turnDoneSeen.Store(true)
			// Synchronously simulate client receiving turn_done and immediately firing queued Turn 2 on the SAME conversation!
			if _, rel, ok := ls.acquireAgentRunInFlight("q-run-2"); ok {
				followUpAcquireOK.Store(true)
				_, _, tErr := ag.ensureAgentTaskManager().CreateTask(
					ag.backgroundContext(), "q-run-2", "q-run-2", "custom-echo", "Echo",
					wsDir, "conv-queue-1", "Turn 2", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
					ls.id, false,
				)
				if tErr == nil {
					followUpTaskOK.Store(true)
				}
				rel()
			}
		}
	}

	runGen, release, ok := ls.acquireAgentRunInFlight("q-run-1")
	if !ok {
		t.Fatal("failed to acquire initial run slot")
	}
	ls.handleAgentRun(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-q1",
		RunID:          "q-run-1",
		TaskID:         "q-run-1",
		AgentID:        "custom-echo",
		Cwd:            wsDir,
		ConversationID: "conv-queue-1",
		Prompt:         "turn 1",
	}, runGen, release)

	if !turnDoneSeen.Load() || !followUpAcquireOK.Load() || !followUpTaskOK.Load() {
		t.Fatalf("sequential queued run at turn_done boundary raced: turnDone=%v acquireOK=%v createTaskOK=%v",
			turnDoneSeen.Load(), followUpAcquireOK.Load(), followUpTaskOK.Load())
	}
}

func TestAgentBatchBHistoryWatchStormGuardPostRunResumeAndPolicyCacheKey(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "project")
	otherDir := filepath.Join(home, "other")
	outsideDir, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(wsDir, 0o755)
	_ = os.MkdirAll(otherDir, 0o755)

	// Create a live-looking Codex rollout JSONL file so TranscriptResult.InProgress == true.
	codexDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "02")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	convID := "01950000-1111-7222-8333-444455556666"
	rolloutPath := filepath.Join(codexDir, "rollout-2027-01-02T10-00-00-"+convID+".jsonl")
	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	rolloutContent := strings.Join([]string{
		`{"timestamp":"` + nowUTC + `","type":"session_meta","payload":{"id":"` + convID + `","cwd":` + mustJSONQuote(t, wsDir) + `}}`,
		`{"timestamp":"` + nowUTC + `","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"timestamp":"` + nowUTC + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"build app"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(rolloutPath, []byte(rolloutContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Virtual clock for watcher timing window (L-108: no 30s sleep!).
	var clockMu sync.Mutex
	virtualNow := time.Now()
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		virtualNow = virtualNow.Add(d)
		clockMu.Unlock()
	}

	origActive := agentHistoryWatchActiveInterval
	origRecheck := agentHistoryWatchInProgressRecheckInterval
	origNowFn := agentHistoryWatchNowFn
	agentHistoryWatchActiveInterval = 20 * time.Millisecond
	agentHistoryWatchInProgressRecheckInterval = 30 * time.Second
	agentHistoryWatchNowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return virtualNow
	}
	defer func() {
		agentHistoryWatchActiveInterval = origActive
		agentHistoryWatchInProgressRecheckInterval = origRecheck
		agentHistoryWatchNowFn = origNowFn
	}()

	policyPath := filepath.Join(t.TempDir(), "policy.json")
	pol := agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{wsDir, otherDir},
		Agents: []agentcli.AgentConfig{
			{ID: agentcli.KindCodex, Kind: agentcli.KindCodex, Enabled: true},
			{ID: agentcli.KindClaude, Kind: agentcli.KindClaude, Enabled: false},
		},
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(t.TempDir(), "history.json"),
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, p agentcli.Policy) []agentcli.DetectedAgent {
			claudeEnabled := true
			if cfg, ok := p.FindAgentConfig(agentcli.KindClaude); ok {
				claudeEnabled = cfg.Enabled
			}
			return []agentcli.DetectedAgent{
				{ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0], Available: true, Enabled: true, SupportsStream: true},
				{ID: agentcli.KindClaude, Name: "Claude", Kind: agentcli.KindClaude, BinaryPath: os.Args[0], Available: true, Enabled: claudeEnabled, SupportsStream: true},
			}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drainOwner := newCapturedSession(ag, "sess-watch-owner", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	watchSeq := ownerSess.bumpAgentHistoryWatchSeq()
	ownerSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hl-1",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: convID,
	}, watchSeq)

	msgs := drainOwner()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgHistoryMessages || !msgs[0].InProgress {
		t.Fatalf("expected initial in_progress history_messages, got %+v", msgs)
	}

	// Let several 20ms active ticks fire while fp == lastFP and virtual clock < 30s:
	// zero redundant refresh messages should be emitted, and watcher stays alive.
	time.Sleep(70 * time.Millisecond)
	if spurious := drainOwner(); len(spurious) != 0 {
		t.Fatalf("unexpected spurious refresh while fp unchanged: %+v", spurious)
	}

	// Advance virtual clock by 31s without touching file -> watcher allows periodic recheck,
	// and when external CLI appends a turn_complete line, watcher pushes refresh=true with InProgress=false!
	advanceClock(31 * time.Second)
	settledContent := rolloutContent +
		`{"timestamp":"` + nowUTC + `","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"All done!"}]}}` + "\n" +
		`{"timestamp":"` + nowUTC + `","type":"event_msg","payload":{"type":"task_complete"}}` + "\n"
	if err := os.WriteFile(rolloutPath, []byte(settledContent), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var sawSettled bool
	for time.Now().Before(deadline) {
		for _, m := range drainOwner() {
			if m.Type == protocol.AgentMsgHistoryMessages && m.Refresh && !m.InProgress {
				sawSettled = true
			}
		}
		if sawSettled {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sawSettled {
		t.Fatal("expected watcher to push settled history_messages(refresh=true, in_progress=false)")
	}

	// Stale watchSeq OR active conversation in AgentTaskManager MUST suppress handleAgentHistoryLoad snapshot!
	ownerSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hl-stale",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: convID,
	}, watchSeq-1)
	if staleMsgs := drainOwner(); len(staleMsgs) != 0 {
		t.Fatalf("stale watchSeq history_load should have been suppressed, got %+v", staleMsgs)
	}

	mgr := ag.ensureAgentTaskManager()
	activeConvTask, activeConvCtx, err := mgr.CreateTask(
		ag.backgroundContext(), "active-conv-t1", "active-conv-r1", agentcli.KindCodex, "Codex",
		wsDir, convID, "Running", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		ownerSess.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	ownerSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hl-active-conv",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: convID,
	}, ownerSess.bumpAgentHistoryWatchSeq())
	activeMsgs := drainOwner()
	if len(activeMsgs) < 2 ||
		activeMsgs[0].Type != protocol.AgentMsgHistoryMessages ||
		activeMsgs[0].InProgress ||
		activeMsgs[1].Type != protocol.AgentMsgTaskSubscribed ||
		activeMsgs[1].TaskID != "active-conv-t1" {
		t.Fatalf("expected settled history_messages(InProgress=false) + task_subscribed reattach for active conversation, got %+v", activeMsgs)
	}
	ownerSess.agentMu.Lock()
	activeConvWatch := ownerSess.agentHistoryWatch
	ownerSess.agentMu.Unlock()
	if activeConvWatch != nil {
		t.Fatalf("history_load during active AgentTaskManager conversation must NOT start external watcher, got %+v", activeConvWatch)
	}

	// Verify policy check 1s cache is keyed on (agentID, cwd, policyMtime):
	// Constrained session checking (codex, wsDir) MUST NOT allow (claude [disabled], wsDir) or (codex, outsideDir) within the same 1s window!
	nonOwner, _ := newCapturedSession(ag, "sess-pol-cache", "ctrl-att-pol", false, false)
	t.Cleanup(nonOwner.cancel)
	if !nonOwner.checkAgentRunPolicy("r1", "run-a", agentcli.KindCodex, wsDir, nil, true) {
		t.Fatal("expected (codex, wsDir) to pass policy check")
	}
	if nonOwner.checkAgentRunPolicy("r2", "run-b", agentcli.KindClaude, wsDir, nil, true) {
		t.Fatal("CACHE BUG: 1s policy cache for codex allowed disabled claude within 1s window!")
	}
	if nonOwner.checkAgentRunPolicy("r3", "run-c", agentcli.KindCodex, outsideDir, nil, true) {
		t.Fatal("CACHE BUG: 1s policy cache for wsDir allowed outsideDir within 1s window!")
	}

	// Verify revokeAgentSessionsForPolicyChange cancels detached active tasks in AgentTaskManager!
	_ = pol.SetAgentEnabled(agentcli.KindCodex, false)
	_ = agentcli.SavePolicy(policyPath, pol)
	ag.revokeAgentSessionsForPolicyChange(ownerSess, pol, agentcli.KindCodex, "")
	if activeConvCtx.Err() == nil {
		t.Fatal("revokeAgentSessionsForPolicyChange failed to cancel detached active task for disabled agent")
	}
	activeConvTask.UpdateStatus(mgr, protocol.AgentTaskStatusCancelled, "", nil)
}

func TestAgentBatchBFramingSheddingArtifactDropGuardAndFastDownscale(t *testing.T) {
	const limit = 8 * 1024

	// 1. AgentMsgHistoryMessages retains at least 1 truncated message instead of Messages = nil!
	histMsg := protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "conv-big",
		Messages: []protocol.AgentHistoryMessage{{
			Role: "assistant",
			Text: strings.Repeat("长文本段落-UTF8-", 3000),
		}},
	}
	frames := splitAgentMessageToFit(histMsg, limit)
	if len(frames) != 1 || len(frames[0]) > limit {
		t.Fatalf("unexpected history_messages frame split: count=%d len=%d", len(frames), len(frames[0]))
	}
	var decodedHist protocol.AgentMessage
	if err := json.Unmarshal(frames[0], &decodedHist); err != nil {
		t.Fatal(err)
	}
	if len(decodedHist.Messages) != 1 || decodedHist.Messages[0].Text == "" {
		t.Fatalf("expected last truncated history message to be retained, got %+v", decodedHist.Messages)
	}

	// 2. Shedding arms for GitStatusResult, GitActionResult, TaskListResult, Catalog.ActiveTasks, FilePreview, and GitDiffResult.
	var manyPaths []string
	for i := 0; i < 400; i++ {
		manyPaths = append(manyPaths, "pkg/module/sub/deep/path/file_"+strings.Repeat("x", 20)+".go")
	}
	var manyTasks []protocol.AgentTaskSummary
	for i := 0; i < 60; i++ {
		manyTasks = append(manyTasks, protocol.AgentTaskSummary{
			TaskID: "task-" + strings.Repeat("a", 24),
			Title:  strings.Repeat("Task title ", 20),
			Error:  strings.Repeat("Error detail ", 40),
			Status: protocol.AgentTaskStatusDone,
		})
	}
	var manyDiffs []protocol.AgentGitFileDiff
	for i := 0; i < 50; i++ {
		manyDiffs = append(manyDiffs, protocol.AgentGitFileDiff{
			Path:   "internal/pkg/file.go",
			Status: "M",
			Hunks: []protocol.AgentGitDiffHunk{{
				Header: "@@ -1,20 +1,20 @@",
				Lines:  []string{strings.Repeat("+added line content ", 30)},
			}},
		})
	}

	cases := []protocol.AgentMessage{
		{
			Type: protocol.AgentMsgGitStatusResult,
			GitStatus: &protocol.AgentGitStatus{
				IsGitRepo:      true,
				Branch:         "main",
				Branches:       manyPaths,
				ModifiedFiles:  manyPaths,
				UntrackedFiles: manyPaths,
			},
		},
		{
			Type:      protocol.AgentMsgGitActionResult,
			OK:        true,
			CommitSHA: "abc1234",
			GitStatus: &protocol.AgentGitStatus{IsGitRepo: true, StagedFiles: manyPaths},
		},
		{
			Type:  protocol.AgentMsgTaskListResult,
			OK:    true,
			Tasks: manyTasks,
		},
		{
			Type: protocol.AgentMsgCatalog,
			Catalog: &protocol.AgentCatalog{
				ActiveTasks: manyTasks,
			},
		},
		{
			Type: protocol.AgentMsgFilePreview,
			FilePreview: &protocol.AgentFilePreview{
				Path:      "main.go",
				StartLine: 10,
				EndLine:   900,
				Content:   strings.Repeat("fmt.Println(\"hello world\")\n", 1000),
			},
		},
		{
			Type: protocol.AgentMsgGitDiffResult,
			GitDiff: &protocol.AgentGitDiff{
				IsGitRepo:  true,
				TotalFiles: len(manyDiffs),
				Files:      manyDiffs,
			},
		},
	}

	for _, tc := range cases {
		out := splitAgentMessageToFit(tc, limit)
		if len(out) != 1 || len(out[0]) > limit {
			t.Fatalf("%s did not fit within %d bytes: frames=%d len=%d", tc.Type, limit, len(out), len(out[0]))
		}
		var parsed protocol.AgentMessage
		if err := json.Unmarshal(out[0], &parsed); err != nil {
			t.Fatalf("%s invalid json: %v", tc.Type, err)
		}
		if parsed.Type == protocol.AgentMsgError {
			t.Fatalf("%s fell back to frame_too_large error instead of shedding: %+v", tc.Type, parsed)
		}
	}

	// 3. Terminal control frames are recognized for extended 20s backpressure budget.
	if !isTerminalAgentControlFrame(protocol.AgentMessage{Type: protocol.AgentMsgError}) ||
		!isTerminalAgentControlFrame(protocol.AgentMessage{Type: protocol.AgentMsgPtyExit}) ||
		!isTerminalAgentControlFrame(protocol.AgentMessage{Type: protocol.AgentMsgEvent, Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone}}) ||
		isTerminalAgentControlFrame(protocol.AgentMessage{Type: protocol.AgentMsgEvent, Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta}}) {
		t.Fatal("isTerminalAgentControlFrame classification mismatch")
	}

	// 4. sendAgentArtifactBytes MUST abort and NOT send artifact_done if ctx cancels mid-chunk!
	ag := &agent{}
	sess, drain := newCapturedSession(ag, "sess-art-drop", "ctrl-owner", true, false)
	var chunkCalls int
	sess.agentSendTestFn = func(m protocol.AgentMessage) {
		if m.Type == protocol.AgentMsgArtifactChunk {
			chunkCalls++
			if chunkCalls == 1 {
				sess.cancel()
			}
		}
		if m.Type == protocol.AgentMsgArtifactDone {
			t.Error("BUG: sendAgentArtifactBytes emitted artifact_done after session cancelled mid-chunk!")
		}
	}
	bigArtifact := make([]byte, protocol.AgentMaxArtifactChunk*3)
	sess.sendAgentArtifactBytes("req-art", protocol.AgentArtifact{ID: "art-1", Sha256: "deadbeef"}, nil, bigArtifact)
	_ = drain()
	if chunkCalls != 1 {
		t.Fatalf("expected chunk loop to stop immediately after cancel at chunk 1, got %d chunks", chunkCalls)
	}

	// 5. downscaleImageWidth fast paths for *image.RGBA and *image.NRGBA.
	rgba := image.NewRGBA(image.Rect(0, 0, 200, 100))
	nrgba := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	wantC := color.NRGBA{R: 12, G: 140, B: 220, A: 255}
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			rgba.SetRGBA(x, y, color.RGBA{R: 12, G: 140, B: 220, A: 255})
			nrgba.SetNRGBA(x, y, wantC)
		}
	}
	s1 := downscaleImageWidth(rgba, 80)
	s2 := downscaleImageWidth(nrgba, 80)
	if s1.Bounds().Dx() != 80 || s1.Bounds().Dy() != 40 || s2.Bounds().Dx() != 80 || s2.Bounds().Dy() != 40 {
		t.Fatalf("unexpected downscale dimensions: rgba=%v nrgba=%v", s1.Bounds(), s2.Bounds())
	}
	if got := color.NRGBAModel.Convert(s2.At(40, 20)).(color.NRGBA); got != wantC {
		t.Fatalf("NRGBA fast-path corrupted pixel color: got %+v, want %+v", got, wantC)
	}
}
