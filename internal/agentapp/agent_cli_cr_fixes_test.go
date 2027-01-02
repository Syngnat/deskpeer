package agentapp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func newNotifyingSession(
	t *testing.T,
	ag *agent,
	sessionID, controllerID string,
	trusted, externalGrant bool,
) (*liveSession, func() []protocol.AgentMessage, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var mu sync.Mutex
	var sent []protocol.AgentMessage
	notify := make(chan struct{}, 1)
	ls := &liveSession{
		agent:         ag,
		id:            sessionID,
		controllerID:  controllerID,
		trusted:       trusted,
		externalGrant: externalGrant,
		headless:      true,
		agentOnly:     true,
		permissions:   protocol.AgentOnlyPermissions(),
		ctx:           ctx,
		cancel:        cancel,
		done:          make(chan struct{}),
		agentSendTestFn: func(m protocol.AgentMessage) {
			mu.Lock()
			sent = append(sent, m)
			mu.Unlock()
			select {
			case notify <- struct{}{}:
			default:
			}
		},
	}
	t.Cleanup(ls.stopAgentCLI)
	get := func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	return ls, get, notify
}

func waitNotifyMsg(
	t *testing.T,
	get func() []protocol.AgentMessage,
	notify <-chan struct{},
	desc string,
	pred func(protocol.AgentMessage) bool,
) protocol.AgentMessage {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		for _, m := range get() {
			if pred(m) {
				return m
			}
		}
		select {
		case <-notify:
		case <-timer.C:
			t.Fatalf("timed out waiting for %s; got=%+v", desc, get())
		}
	}
}

func TestCR1BackgroundTaskUpdatesPushToOriginAndAllOwnerSessionsDeduplicated(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "ws")
	gateDir := filepath.Join(home, "gates")
	for _, d := range []string{wsDir, gateDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mockBin := buildMockAgyBinary(t, home)
	policyPath := filepath.Join(home, "agent-cli-policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(home, "agent-cli-sessions.json"),
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Antigravity CLI", Kind: agentcli.KindAgy,
				BinaryPath: mockBin, Available: true, Enabled: true, SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	owner1, getOwner1, notify1 := newNotifyingSession(t, ag, "sess-cr1-owner1", "ctrl-owner-1", true, false)
	owner2, getOwner2, notify2 := newNotifyingSession(t, ag, "sess-cr1-owner2", "ctrl-owner-2", true, false)
	guest, getGuest, _ := newNotifyingSession(t, ag, "sess-cr1-guest", "guest-ext", false, false)
	for _, ls := range []*liveSession{owner1, owner2, guest} {
		if _, err := ag.registerLiveSession(ls); err != nil {
			t.Fatal(err)
		}
	}

	// Start a run with ApprovalPolicy=strict and dangerous prompt so EvaluateRunApproval
	// transitions the task through awaiting_approval -> running -> done!
	rawRun, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      "req-cr1",
		RunID:          "run-cr1",
		TaskID:         "task-cr1",
		AgentID:        agentcli.KindAgy,
		Cwd:            wsDir,
		Mode:           agentcli.ModeAsk,
		ApprovalPolicy: protocol.AgentApprovalPolicyStrict,
		Prompt:         "TAG=cr1|CONV=conv-cr1|GATEDIR=" + gateDir + "|rm -rf build",
	})
	if err != nil {
		t.Fatal(err)
	}
	owner1.handleAgentMessage(rawRun)

	apr1 := waitNotifyMsg(t, getOwner1, notify1, "owner1 awaiting_approval task_update", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil &&
			m.Task.TaskID == "task-cr1" && m.Task.Status == protocol.AgentTaskStatusAwaitingApproval &&
			m.Task.PendingApproval != nil
	})
	waitNotifyMsg(t, getOwner2, notify2, "owner2 awaiting_approval task_update", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil &&
			m.Task.TaskID == "task-cr1" && m.Task.Status == protocol.AgentTaskStatusAwaitingApproval
	})

	// Approve from peer owner2 session and release mock subprocess to finish!
	owner2.handleAgentApprovalDecision(protocol.AgentMessage{
		Type:       protocol.AgentMsgApprovalDecision,
		ApprovalID: apr1.Task.PendingApproval.ID,
		Decision:   protocol.AgentApprovalAllowOnce,
	})
	if err := os.WriteFile(filepath.Join(gateDir, "cr1.release"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	waitNotifyMsg(t, getOwner1, notify1, "owner1 done task_update", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil &&
			m.Task.TaskID == "task-cr1" && m.Task.Status == protocol.AgentTaskStatusDone
	})
	waitNotifyMsg(t, getOwner2, notify2, "owner2 done task_update", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil &&
			m.Task.TaskID == "task-cr1" && m.Task.Status == protocol.AgentTaskStatusDone
	})

	// Verify deduplication on owner1 (attached subscriber must NOT receive double task_update frames)
	// and isolation on guest (guest must receive zero owner task_updates).
	countStatus := func(msgs []protocol.AgentMessage, taskID, st string) int {
		n := 0
		for _, m := range msgs {
			if m.Type == protocol.AgentMsgTaskUpdate && m.Task != nil && m.Task.TaskID == taskID && m.Task.Status == st {
				n++
			}
		}
		return n
	}
	if got := countStatus(getOwner1(), "task-cr1", protocol.AgentTaskStatusAwaitingApproval); got != 1 {
		t.Fatalf("owner1 awaiting_approval task_update count = %d, want 1 (deduplicated)", got)
	}
	if got := countStatus(getOwner1(), "task-cr1", protocol.AgentTaskStatusDone); got != 1 {
		t.Fatalf("owner1 done task_update count = %d, want 1 (deduplicated)", got)
	}
	if len(getGuest()) != 0 {
		t.Fatalf("guest session received owner messages: %+v", getGuest())
	}

	// Guest-owned task transitions must NOT broadcast to owner sessions.
	mgr := ag.ensureAgentTaskManager()
	guestTask, _, err := mgr.CreateTask(
		ag.backgroundContext(), "task-guest-only", "run-guest-only", agentcli.KindAgy, "Agy",
		wsDir, "conv-guest-1", "Guest task", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		guest.id, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	guestTask.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	if got := countStatus(getOwner1(), "task-guest-only", protocol.AgentTaskStatusDone); got != 0 {
		t.Fatalf("owner1 unexpectedly received guest task_update (%d)", got)
	}
}

func TestCR2CrewTaskCtxAbortsLiveRunsAndCancelHooksSyncCrewState(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}

	var coordTurn atomic.Int32
	coordWakeStarted := make(chan struct{})
	coordWakeAborted := make(chan struct{})
	w1Started := make(chan string, 1)
	w1Aborted := make(chan struct{})
	w2Started := make(chan string, 1)
	w2Aborted := make(chan struct{})

	ag, ownerSess, getSent, notify := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			if coordTurn.Add(1) == 1 {
				planFile := filepath.Join(t.TempDir(), "plan.json")
				_ = os.WriteFile(planFile, []byte(`[
					{"task_id":"t1","title":"Worker 1","spec":"Run 1"},
					{"task_id":"t2","title":"Worker 2","spec":"Run 2"}
				]`), 0o600)
				runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
				return agentcli.StreamRunResult{ConversationID: "conv-coord-cr2"}, nil
			}
			close(coordWakeStarted)
			<-ctx.Done()
			close(coordWakeAborted)
			return agentcli.StreamRunResult{ConversationID: "conv-coord-cr2", Cancelled: true}, ctx.Err()
		}
		dID := req.OrchEnv[agentcli.OrchEnvDispatchID]
		if dID == "w1" {
			w1Started <- dID
			<-ctx.Done()
			close(w1Aborted)
		} else {
			w2Started <- dID
			<-ctx.Done()
			close(w2Aborted)
		}
		return agentcli.StreamRunResult{ConversationID: "conv-" + dID, Cancelled: true}, ctx.Err()
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "cr2-start", CrewID: "crew-cr2",
		AgentID: "codex", Cwd: wsDir, Prompt: "Verify taskCtx and cancel sync",
	})
	<-w1Started
	<-w2Started

	// 1. Cancelling worker w1 via handleAgentTaskCancel MUST notify crew.stopCrewWorker("w1")
	// AND cancel w1's live turnCtx via bgTask's taskCtx without killing w2 or the Crew!
	ownerSess.handleAgentTaskCancel(protocol.AgentMessage{
		Type: protocol.AgentMsgTaskCancel, RequestID: "tc-w1", TaskID: "crew-cr2-w1",
	})
	select {
	case <-w1Aborted:
	case <-time.After(5 * time.Second):
		t.Fatal("worker w1 live subprocess context was not aborted on handleAgentTaskCancel")
	}
	waitNotifyMsg(t, getSent, notify, "snapshot showing w1 stopped", func(m protocol.AgentMessage) bool {
		if m.Type != protocol.AgentMsgCrewSnapshot || m.Crew == nil {
			return false
		}
		for _, wk := range m.Crew.Workers {
			if wk.DispatchID == "w1" && wk.Lifecycle == protocol.AgentCrewWorkerLifecycleDormant && wk.ProgressNote == "Stopped." {
				return m.Crew.Status != protocol.AgentCrewStatusCancelled
			}
		}
		return false
	})
	select {
	case <-w2Aborted:
		t.Fatal("cancelling worker w1 accidentally aborted worker w2")
	default:
	}

	// 2. Wake Coordinator into Turn 2 (reactivateCrewTask) and cancel coordTask directly via taskMgr.CancelTask
	// to prove reactivateCrewTask's returned taskCtx is wired to turnCtx!
	ownerSess.handleAgentCrewSend(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewSend, CrewID: "crew-cr2", Prompt: "Wake coordinator turn 2",
	})
	select {
	case <-coordWakeStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("coordinator wake turn 2 did not start")
	}
	if _, err := ag.ensureAgentTaskManager().CancelTask("coord-crew-cr2", ownerSess.id, false); err != nil {
		t.Fatalf("direct CancelTask(coord-crew-cr2): %v", err)
	}
	select {
	case <-coordWakeAborted:
	case <-time.After(5 * time.Second):
		t.Fatal("direct taskMgr.CancelTask on reactivated coordinator task did not abort Turn 2 subprocess")
	}
	select {
	case <-w2Aborted:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling coordinator task did not tear down remaining worker w2")
	}
	waitNotifyMsg(t, getSent, notify, "crew cancelled snapshot", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgCrewSnapshot && m.Crew != nil && m.Crew.Status == protocol.AgentCrewStatusCancelled
	})
}

func TestCR2CrewDiskPolicyWatchRevokesDisabledWorkerAndCoordinator(t *testing.T) {
	origInterval := agentPolicyWatchInterval
	agentPolicyWatchInterval = 10 * time.Millisecond
	// Register restore BEFORE newTestCrewHarness so LIFO cleanup waits for crew.wg first (zero race).
	t.Cleanup(func() {
		agentPolicyWatchInterval = origInterval
	})

	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{
		{ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0], Enabled: true, Available: true, SupportsStream: true},
		{ID: "claude", Name: "Claude", Kind: agentcli.KindClaude, BinaryPath: os.Args[0], Enabled: true, Available: true, SupportsStream: true},
	}

	claudeStarted := make(chan map[string]string, 1)
	claudeAborted := make(chan struct{})
	codexWorkerStarted := make(chan struct{})
	codexWorkerAborted := make(chan struct{})

	ag, ownerSess, getSent, notify := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			planFile := filepath.Join(t.TempDir(), "plan.json")
			_ = os.WriteFile(planFile, []byte(`[
				{"task_id":"t-claude","title":"Claude Slice","spec":"S1","agent_id":"claude"},
				{"task_id":"t-codex","title":"Codex Slice","spec":"S2","agent_id":"codex"}
			]`), 0o600)
			runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
			return agentcli.StreamRunResult{ConversationID: "conv-pol"}, nil
		}
		if req.Agent.ID == "claude" {
			claudeStarted <- req.OrchEnv
			<-ctx.Done()
			close(claudeAborted)
		} else {
			close(codexWorkerStarted)
			<-ctx.Done()
			close(codexWorkerAborted)
		}
		return agentcli.StreamRunResult{Cancelled: true}, ctx.Err()
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "pol-1", CrewID: "crew-pol",
		AgentID: "codex", Cwd: wsDir, Prompt: "Cross-process policy watch test",
	})
	claudeEnv := <-claudeStarted
	<-codexWorkerStarted

	// 1. Simulate external process (DeskPeer.exe) editing agent-cli-policy.json on disk to disable claude.
	pol, err := ag.loadAgentCLIPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if err := pol.SetAgentEnabled("claude", false); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(ag.effectiveAgentPolicyPath(), pol); err != nil {
		t.Fatal(err)
	}
	bump := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(ag.effectiveAgentPolicyPath(), bump, bump)

	select {
	case <-claudeAborted:
	case <-time.After(5 * time.Second):
		t.Fatal("disk policy watcher did not abort disabled claude worker")
	}
	if code, _, _ := runOrchCLIInProcess(claudeEnv, "--json", "note", "still alive?"); code == 0 {
		t.Fatal("expected disabled worker capability token to be revoked")
	}
	select {
	case <-codexWorkerAborted:
		t.Fatal("disabling claude on disk accidentally aborted codex worker")
	default:
	}

	// 2. Disable coordinator agent codex on disk -> whole Crew must cancel!
	if err := pol.SetAgentEnabled("codex", false); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(ag.effectiveAgentPolicyPath(), pol); err != nil {
		t.Fatal(err)
	}
	bump2 := bump.Add(2 * time.Second)
	_ = os.Chtimes(ag.effectiveAgentPolicyPath(), bump2, bump2)

	select {
	case <-codexWorkerAborted:
	case <-time.After(5 * time.Second):
		t.Fatal("disabling coordinator agent on disk did not abort remaining worker")
	}
	waitNotifyMsg(t, getSent, notify, "crew policy cancelled snapshot", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgCrewSnapshot && m.Crew != nil && m.Crew.Status == protocol.AgentCrewStatusCancelled
	})
}

func TestCR4WorkerPreTurnCancelInterruptStartupRaceTurn1AndTurn2(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}

	var seenPrompts []string
	var promptsMu sync.Mutex
	var crewRef *managedCrewRun
	var injectedTurn2PreCancel atomic.Bool

	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		promptsMu.Lock()
		turnN := len(seenPrompts) + 1
		seenPrompts = append(seenPrompts, req.Prompt)
		promptsMu.Unlock()

		if turnN == 1 {
			// Mid-turn interrupt steer triggers Turn 2!
			_, _ = crewRef.deliverCoordinatorSend("w1", "TURN2_FIRST_STEER", true, "user")
			<-ctx.Done()
			return agentcli.StreamRunResult{ConversationID: "conv-w-race", Cancelled: true}, ctx.Err()
		}
		runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "done")
		return agentcli.StreamRunResult{ConversationID: "conv-w-race"}, nil
	})
	origSend := ownerSess.agentSendTestFn
	ownerSess.agentSendTestFn = func(m protocol.AgentMessage) {
		if origSend != nil {
			origSend(m)
		}
		// Right after Turn 1 consumes TURN2_FIRST_STEER and unlocks c.mu, it calls broadcastSnapshot("")
		// while wn.turnCancel is still nil before Turn 2 acquires c.mu.Lock()!
		promptsMu.Lock()
		doneTurn1 := len(seenPrompts) == 1
		promptsMu.Unlock()
		if doneTurn1 && m.Type == protocol.AgentMsgCrewSnapshot && injectedTurn2PreCancel.CompareAndSwap(false, true) {
			_, _ = crewRef.deliverCoordinatorSend("w1", "TURN2_PRE_CANCEL_REPLACE_STEER", true, "user")
		}
	}

	crewMgr := ag.ensureAgentCrewManager()
	_, _ = crewMgr.ensureLoopbackServer()
	runCtx, runCancel := context.WithCancel(ag.backgroundContext())
	defer runCancel()
	crewRef = &managedCrewRun{
		mgr:           crewMgr,
		id:            "crew-cr4",
		summary:       protocol.AgentCrewRunSummary{CrewID: "crew-cr4", Status: protocol.AgentCrewStatusWaitingWorkers, MaxParallel: 2},
		taskByID:      make(map[string]*crewTaskNode),
		workerByID:    make(map[string]*crewWorkerNode),
		workerInbox:   make(map[string][]agentcli.OrchMailItem),
		mailLookup:    make(map[string]crewMailOrigin),
		subscribers:   map[*liveSession]struct{}{ownerSess: {}},
		realCwd:       wsDir,
		allowedRoots:  []string{wsDir},
		allowedAgents: agents,
		ctx:           runCtx,
		cancel:        runCancel,
	}
	_ = crewMgr.registerCrew(crewRef)
	tok, err := crewMgr.mintCapabilityToken("crew-cr4", protocol.AgentCrewRoleWorker, "t1", "w1")
	if err != nil {
		t.Fatal(err)
	}
	tn := &crewTaskNode{data: protocol.AgentCrewTask{TaskID: "t1", Title: "T1", Status: protocol.AgentCrewTaskStatusDispatched, AssignedDispatchID: "w1"}}
	crewRef.tasks = []*crewTaskNode{tn}
	crewRef.taskByID["t1"] = tn
	wn := &crewWorkerNode{
		data:     protocol.AgentCrewWorker{DispatchID: "w1", TaskID: "t1", AgentID: "codex", Lifecycle: protocol.AgentCrewWorkerLifecycleRunning},
		agent:    agents[0],
		runCwd:   wsDir,
		tokenHex: tok,
	}
	crewRef.workers = []*crewWorkerNode{wn}
	crewRef.workerByID["w1"] = wn

	// Deterministically deliver Interrupt:true BEFORE executeWorkerLoop sets wn.turnCancel on Turn 1!
	if _, err := crewRef.deliverCoordinatorSend("w1", "URGENT_PRE_START_STEER", true, "user"); err != nil {
		t.Fatal(err)
	}
	crewRef.executeWorkerLoop(wn, tn, "INITIAL_WORKER_SPEC_PROMPT")

	promptsMu.Lock()
	defer promptsMu.Unlock()
	if len(seenPrompts) != 2 {
		t.Fatalf("expected 2 worker turns, got %d: %v", len(seenPrompts), seenPrompts)
	}
	if !strings.Contains(seenPrompts[0], "INITIAL_WORKER_SPEC_PROMPT") || !strings.Contains(seenPrompts[0], "URGENT_PRE_START_STEER") {
		t.Fatalf("Turn 1 must preserve BOTH initial task spec AND pre-turnCancel urgent steer:\n%s", seenPrompts[0])
	}
	if strings.Contains(seenPrompts[1], "INITIAL_WORKER_SPEC_PROMPT") ||
		strings.Contains(seenPrompts[1], "TURN2_FIRST_STEER") ||
		!strings.Contains(seenPrompts[1], "TURN2_PRE_CANCEL_REPLACE_STEER") {
		t.Fatalf("Turn 2 pre-turnCancel interrupt must replace prompt with latest steer:\n%s", seenPrompts[1])
	}
}

func TestCR2RecordAgentCancelSyncNotifiesCrewByRunID(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	workerStarted := make(chan struct{})
	workerAborted := make(chan struct{})
	ag, ownerSess, getSent, notify := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			var pl []map[string]string
			_ = json.Unmarshal([]byte(`[{"task_id":"t1","title":"T1","spec":"S1"}]`), &pl)
			planFile := filepath.Join(t.TempDir(), "p.json")
			raw, _ := json.Marshal(pl)
			_ = os.WriteFile(planFile, raw, 0o600)
			runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
			return agentcli.StreamRunResult{ConversationID: "conv-rc"}, nil
		}
		close(workerStarted)
		<-ctx.Done()
		close(workerAborted)
		return agentcli.StreamRunResult{Cancelled: true}, ctx.Err()
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "rc-1", CrewID: "crew-rc", RunID: "coord-run-rc",
		AgentID: "codex", Cwd: wsDir, Prompt: "Cancel via AgentMsgCancel(RunID)",
	})
	<-workerStarted
	// Wait until coordinator finished Turn 1 (Status == waiting_workers, coordTask Status == done!)
	// and then send AgentMsgCancel{RunID: "coord-run-rc"} via recordAgentCancelSync!
	waitNotifyMsg(t, getSent, notify, "waiting_workers snapshot", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgCrewSnapshot && m.Crew != nil && m.Crew.Status == protocol.AgentCrewStatusWaitingWorkers
	})
	ownerSess.recordAgentCancelSync("coord-run-rc")
	select {
	case <-workerAborted:
	case <-time.After(5 * time.Second):
		t.Fatal("recordAgentCancelSync(coordRunID) did not force-cancel Crew and its workers")
	}
	crew, _ := ag.ensureAgentCrewManager().Get("crew-rc")
	crew.mu.Lock()
	st := crew.summary.Status
	crew.mu.Unlock()
	if st != protocol.AgentCrewStatusCancelled {
		t.Fatalf("expected Crew cancelled by recordAgentCancelSync, got %s", st)
	}
}
