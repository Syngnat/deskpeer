package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func newHostCRPTYTestAgent(t *testing.T, fakeBin string) (*agent, string) {
	t.Helper()
	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(realBase, "pty-ws")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(realBase, "agent-cli-policy.json")
	historyPath := filepath.Join(realBase, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = true
	pol.AllowedRoots = []string{wsDir}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-host-cr"
	ag := &agent{
		identity:         target,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  realBase,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindAgy,
				Name:           "Antigravity CLI",
				Kind:           agentcli.KindAgy,
				BinaryPath:     fakeBin,
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	t.Cleanup(ag.shutdownAgentTaskManager)
	return ag, wsDir
}

// Finding 2: Dedicated agentcli.Runner per agentManagedPTY so closing an older
// PTY never poisons s.agentRunner or kills a newly opened PTY.
func TestHostCRDedicatedRunnerPerManagedPTY(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	ag, wsDir := newHostCRPTYTestAgent(t, fakeBin)

	sess, stream := newPtyTestSession(ag, "owner-ded-1", "ctrl-owner", true, false)
	t.Cleanup(sess.stopAgentCLI)

	// Open PTY #1
	sess.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "open-1",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-1",
			Cols:           80,
			Rows:           24,
		},
	})
	stream.waitOutputContains(t, "PTY_BANNER_READY")

	sess.agentMu.Lock()
	mp1 := sess.agentPtyManaged
	sessRunner := sess.agentRunner
	sess.agentMu.Unlock()
	if mp1 == nil || mp1.runner == nil {
		t.Fatal("expected mp1 with dedicated runner")
	}
	if sessRunner != nil && mp1.runner == sessRunner {
		t.Fatal("mp1 must NOT share s.agentRunner")
	}

	// Open PTY #2 on the SAME session (triggers prevManaged.detachAndClose -> mp1.runner.Close)
	sess.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 2,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "open-2",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-2",
			Cols:           100,
			Rows:           30,
		},
	})
	<-mp1.done

	sess.agentMu.Lock()
	mp2 := sess.agentPtyManaged
	sess.agentMu.Unlock()
	if mp2 == nil || mp2 == mp1 || mp2.runner == nil || mp2.runner == mp1.runner {
		t.Fatalf("expected distinct dedicated runner on mp2: mp1=%p mp2=%p", mp1, mp2)
	}
	if !mp2.isAlive() {
		t.Fatal("closing mp1 poisoned/killed mp2")
	}

	// Resize & live stdin/stdout on mp2 MUST work cleanly!
	sess.execAgentPtyResize(agentPtyOp{
		kind:  agentPtyOpResize,
		epoch: 3,
		msg: protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyResize,
			RequestID: "resize-2",
			AgentID:   agentcli.KindAgy,
			Cols:      120,
			Rows:      40,
		},
	})
	sess.handleAgentPtyInput(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyInput,
		RequestID: "in-2",
		AgentID:   agentcli.KindAgy,
		Data:      protocol.EncodeAgentPtyData([]byte("PING:dedicated-runner\r\n")),
	})
	stream.waitOutputContains(t, "PONG:dedicated-runner")

	// Explicit pty_close closes mp2 cleanly.
	sess.execAgentPtyClose(agentPtyOp{kind: agentPtyOpClose, epoch: 4})
	<-mp2.done
	if mp2.isAlive() {
		t.Fatal("mp2 remained alive after execAgentPtyClose")
	}
}

// Finding 3: stopAgentCLI vs execAgentPtyOpen / attachToSession race + readLoop
// unconditional untrackExitedParkedPTY.
func TestHostCRStopAgentCLIVsAttachNoClobberAndReadLoopUntracksAlways(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	ag, wsDir := newHostCRPTYTestAgent(t, fakeBin)

	var timerMu sync.Mutex
	var timers []*fakeManualTimer
	origAfter := agentPtyAfterFunc
	agentPtyAfterFunc = func(d time.Duration, fn func()) agentPtyTimerHandle {
		ft := &fakeManualTimer{d: d, fn: fn}
		timerMu.Lock()
		timers = append(timers, ft)
		timerMu.Unlock()
		return ft
	}
	t.Cleanup(func() { agentPtyAfterFunc = origAfter })

	owner1, stream1 := newPtyTestSession(ag, "owner-race-1", "ctrl-owner", true, false)
	owner1.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyOpen,
			RequestID: "open-race-1",
			AgentID:   agentcli.KindAgy,
			Cwd:       wsDir,
			Cols:      80,
			Rows:      24,
		},
	})
	stream1.waitOutputContains(t, "PTY_BANNER_READY")

	owner1.agentMu.Lock()
	mp := owner1.agentPtyManaged
	owner1.agentMu.Unlock()
	if mp == nil {
		t.Fatal("expected active agentPtyManaged")
	}

	// Simulate stopAgentCLI taking ownership and parking mp right before
	// execAgentPtyOpen reaches attachToSession / cleanup check.
	owner1.stopAgentCLI()

	timerMu.Lock()
	graceTimer := timers[len(timers)-1]
	timerMu.Unlock()

	if owner1.releaseOwnedPTYIfStillCurrent(mp, 1) {
		t.Fatal("releaseOwnedPTYIfStillCurrent must return false once stopAgentCLI took ownership")
	}
	if mp.attachToSession(owner1, "late-attach", 1) {
		t.Fatal("attachToSession must return false on closed session")
	}

	mp.mu.Lock()
	stillParked := mp.parked
	attached := mp.attached
	mp.mu.Unlock()
	if !stillParked || attached != nil || graceTimer.isStopped() || !mp.isAlive() {
		t.Fatalf("late attachToSession clobbered parked PTY: parked=%v attached=%v timerStopped=%v alive=%v",
			stillParked, attached, graceTimer.isStopped(), mp.isAlive())
	}

	// Verify readLoop ALWAYS calls untrackExitedParkedPTY even when mp.parked is false!
	mp.mu.Lock()
	mp.parked = false
	mp.mu.Unlock()
	mp.detachAndClose()
	<-mp.done

	ag.parkedPtyMu.Lock()
	remaining := len(ag.parkedPtys)
	ag.parkedPtyMu.Unlock()
	if remaining != 0 {
		t.Fatalf("dead PTY leaked in a.parkedPtys after readLoop exit: len=%d", remaining)
	}
}

// Finding 4: mp.ring stdout ordering is preserved strictly ahead of live chunks,
// and failed sendAgentMsgCtx re-buffers + detaches cleanly without inversion.
func TestHostCRPtyRingOrderingAndBackpressureNoInversion(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	ag, wsDir := newHostCRPTYTestAgent(t, fakeBin)

	// Part A: pre-existing buffered bytes in mp.ring MUST flush before live stdout.
	ownerA, streamA := newPtyTestSession(ag, "owner-ord-A", "ctrl-owner", true, false)
	t.Cleanup(ownerA.stopAgentCLI)
	ownerA.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "ord-A",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-ord-a",
			Cols:           80,
			Rows:           24,
		},
	})
	streamA.waitOutputContains(t, "PTY_BANNER_READY")

	ownerA.agentMu.Lock()
	mpA := ownerA.agentPtyManaged
	ownerA.agentMu.Unlock()

	mpA.deliverMu.Lock()
	mpA.mu.Lock()
	mpA.ring.Write([]byte("BUFFERED_FIRST_SENTINEL\n"))
	mpA.mu.Unlock()
	mpA.deliverMu.Unlock()

	ownerA.handleAgentPtyInput(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyInput,
		RequestID: "ord-A",
		AgentID:   agentcli.KindAgy,
		Data:      protocol.EncodeAgentPtyData([]byte("PING:LIVE_SECOND_SENTINEL\r\n")),
	})
	outA := streamA.waitOutputContains(t, "PONG:LIVE_SECOND_SENTINEL")
	idxFirst := strings.Index(outA, "BUFFERED_FIRST_SENTINEL")
	idxSecond := strings.Index(outA, "PONG:LIVE_SECOND_SENTINEL")
	if idxFirst < 0 || idxFirst >= idxSecond {
		t.Fatalf("stdout ordering inverted: buffered idx=%d, live idx=%d, out=%q", idxFirst, idxSecond, outA)
	}
	ownerA.execAgentPtyClose(agentPtyOp{kind: agentPtyOpClose, epoch: 2})
	<-mpA.done

	// Part B: sendAgentMsgCtx returning false detaches sink and re-buffers in
	// chronological order so subsequent output appends AFTER stranded bytes.
	ownerB, streamB := newPtyTestSession(ag, "owner-ord-B", "ctrl-owner", true, false)
	ownerB.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "ord-B",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-ord-b",
			Cols:           80,
			Rows:           24,
		},
	})
	streamB.waitOutputContains(t, "PTY_BANNER_READY")
	ownerB.agentMu.Lock()
	mpB := ownerB.agentPtyManaged
	ownerB.agentMu.Unlock()

	// Cancel ownerB's session context so sendAgentMsgCtx returns false without
	// closing the PTY, simulating an SCTP send failure/backpressure timeout.
	ownerB.cancel()
	if err := mpB.writer.enqueue([]byte("PING:STRANDED_FIRST\r\n")); err != nil {
		t.Fatalf("enqueue stranded first: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mpB.mu.Lock()
		att := mpB.attached
		tmp := mpB.ring
		if len(mpB.ring.buf) > 0 {
			cp := make([]byte, len(mpB.ring.buf))
			copy(cp, mpB.ring.buf)
			tmp.buf = cp
		}
		ringStr := string(tmp.Drain())
		mpB.mu.Unlock()
		if att == nil && strings.Contains(ringStr, "PONG:STRANDED_FIRST") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for failed send detach & re-buffer: att=%v ring=%q", att, ringStr)
		}
		runtime.Gosched()
	}

	if err := mpB.writer.enqueue([]byte("PING:FOLLOWUP_SECOND\r\n")); err != nil {
		t.Fatalf("enqueue followup second: %v", err)
	}
	ownerB.stopAgentCLI()

	// Reclaim on ownerC and verify STRANDED_FIRST arrives strictly before FOLLOWUP_SECOND!
	ownerC, streamC := newPtyTestSession(ag, "owner-ord-C", "ctrl-owner", true, false)
	t.Cleanup(ownerC.stopAgentCLI)
	ownerC.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "ord-C",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-ord-b",
			Cols:           80,
			Rows:           24,
		},
	})
	outC := streamC.waitOutputContains(t, "PONG:FOLLOWUP_SECOND")
	i1 := strings.Index(outC, "PONG:STRANDED_FIRST")
	i2 := strings.Index(outC, "PONG:FOLLOWUP_SECOND")
	if i1 < 0 || i1 >= i2 {
		t.Fatalf("reclaimed stdout ordering inverted: first=%d second=%d out=%q", i1, i2, outC)
	}
}

// Finding 5: parkDetachedOwnerPTY arms graceTimer under a.parkedPtyMu and
// parkGen prevents a stale timer callback from killing a re-parked PTY.
func TestHostCRParkGraceTimerArmedUnderLockAndParkGenGuard(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	ag, wsDir := newHostCRPTYTestAgent(t, fakeBin)

	type armedTimer struct {
		ft *fakeManualTimer
		fn func()
	}
	var timerMu sync.Mutex
	var armed []armedTimer
	origAfter := agentPtyAfterFunc
	agentPtyAfterFunc = func(d time.Duration, fn func()) agentPtyTimerHandle {
		ft := &fakeManualTimer{d: d, fn: fn}
		timerMu.Lock()
		armed = append(armed, armedTimer{ft: ft, fn: fn})
		timerMu.Unlock()
		return ft
	}
	t.Cleanup(func() { agentPtyAfterFunc = origAfter })

	// Park #1
	owner1, stream1 := newPtyTestSession(ag, "owner-gen-1", "ctrl-owner", true, false)
	owner1.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "gen-1",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-gen",
			Cols:           80,
			Rows:           24,
		},
	})
	stream1.waitOutputContains(t, "PTY_BANNER_READY")
	owner1.agentMu.Lock()
	mp := owner1.agentPtyManaged
	owner1.agentMu.Unlock()
	owner1.stopAgentCLI()

	timerMu.Lock()
	if len(armed) != 1 {
		timerMu.Unlock()
		t.Fatalf("expected 1 armed timer after Park #1, got %d", len(armed))
	}
	timer1 := armed[0]
	timerMu.Unlock()

	// Reclaim (must stop timer1 and bump parkGen)
	reclaimed := ag.reclaimParkedPTY(agentcli.KindAgy, wsDir, "conv-gen")
	if reclaimed != mp {
		t.Fatalf("reclaimParkedPTY returned %p, want %p", reclaimed, mp)
	}
	if !timer1.ft.isStopped() {
		t.Fatal("reclaimParkedPTY failed to cancel Park #1 grace timer")
	}

	// Re-park the same PTY under the same key (Park #2)
	ag.parkDetachedOwnerPTY(mp)
	timerMu.Lock()
	if len(armed) != 2 {
		timerMu.Unlock()
		t.Fatalf("expected 2 armed timers after Park #2, got %d", len(armed))
	}
	timer2 := armed[1]
	timerMu.Unlock()

	// Simulate Park #1's stale timer callback firing after racing past Stop()!
	timer1.fn()

	ag.parkedPtyMu.Lock()
	countAfterStale := len(ag.parkedPtys)
	ag.parkedPtyMu.Unlock()
	if countAfterStale != 1 || !mp.isAlive() {
		t.Fatalf("stale Park #1 timer callback killed re-parked PTY: count=%d alive=%v", countAfterStale, mp.isAlive())
	}

	// Now fire Park #2's active timer -> MUST expire and close cleanly.
	timer2.ft.fire()
	<-mp.done
	ag.parkedPtyMu.Lock()
	countAfterReal := len(ag.parkedPtys)
	ag.parkedPtyMu.Unlock()
	if countAfterReal != 0 || mp.isAlive() {
		t.Fatalf("active Park #2 timer failed to expire PTY: count=%d alive=%v", countAfterReal, mp.isAlive())
	}
}

// Finding 6: Non-owner guest runs MUST NOT purge the owner's parked PTYs.
func TestHostCRGuestRunDoesNotPurgeOwnerParkedPTY(t *testing.T) {
	fakeBin := buildUXPillarsFakeCLI(t)
	ag, wsDir := newHostCRPTYTestAgent(t, fakeBin)

	owner1, stream1 := newPtyTestSession(ag, "owner-iso-1", "ctrl-owner", true, false)
	owner1.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type:           protocol.AgentMsgPtyOpen,
			RequestID:      "iso-open",
			AgentID:        agentcli.KindAgy,
			Cwd:            wsDir,
			ConversationID: "conv-owner-iso",
			Cols:           80,
			Rows:           24,
		},
	})
	stream1.waitOutputContains(t, "PTY_BANNER_READY")
	owner1.agentMu.Lock()
	ownerMP := owner1.agentPtyManaged
	owner1.agentMu.Unlock()
	owner1.stopAgentCLI()

	ag.parkedPtyMu.Lock()
	before := len(ag.parkedPtys)
	ag.parkedPtyMu.Unlock()
	if before != 1 || !ownerMP.isAlive() {
		t.Fatalf("expected 1 live owner parked PTY before guest run, got count=%d", before)
	}

	// External guest starts a stream run in the SAME workspace and agent.
	guestSess, _ := newPtyTestSession(ag, "guest-iso-1", "guest-ext", false, true)
	guestSess.handleAgentRun(protocol.AgentMessage{
		Type:      protocol.AgentMsgRun,
		RequestID: "guest-run-1",
		RunID:     "run-guest-iso",
		AgentID:   agentcli.KindAgy,
		Cwd:       wsDir,
		Prompt:    "guest task must not kill owner parked PTY",
	}, 0, nil)
	guestSess.stopAgentCLI()

	ag.parkedPtyMu.Lock()
	after := len(ag.parkedPtys)
	ag.parkedPtyMu.Unlock()
	if after != 1 || !ownerMP.isAlive() {
		t.Fatalf("guest RunStream purged owner's parked PTY: count=%d alive=%v", after, ownerMP.isAlive())
	}
	ag.purgeAllParkedPTYs()
	<-ownerMP.done
}

// Finding 7a: Closing a Crew while startWorkerForTask is mid-flight MUST cancel
// and mark bgTask cancelled so no active task slot leaks in agentTaskManager.
func TestHostCRCrewStartWorkerClosedCancelsBgTaskSlot(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(_ context.Context, _ agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		return agentcli.StreamRunResult{ConversationID: "conv-slot"}, nil
	})
	mgr := ag.ensureAgentCrewManager()
	runCtx, runCancel := context.WithCancel(ag.backgroundContext())
	defer runCancel()

	crew := &managedCrewRun{
		mgr:            mgr,
		id:             "crew-slot-leak",
		summary:        protocol.AgentCrewRunSummary{CrewID: "crew-slot-leak", Cwd: wsDir, BaseRef: "HEAD", Status: protocol.AgentCrewStatusPlanning, MaxParallel: 2},
		taskByID:       make(map[string]*crewTaskNode),
		workerByID:     make(map[string]*crewWorkerNode),
		workerInbox:    make(map[string][]agentcli.OrchMailItem),
		mailLookup:     make(map[string]crewMailOrigin),
		subscribers:    map[*liveSession]struct{}{ownerSess: {}},
		ownerSessionID: ownerSess.id,
		realCwd:        wsDir,
		allowedRoots:   []string{wsDir},
		allowedAgents:  agents,
		ctx:            runCtx,
		cancel:         runCancel,
	}
	tn := &crewTaskNode{data: protocol.AgentCrewTask{TaskID: "t1", Title: "Slot test", Status: protocol.AgentCrewTaskStatusReady}}
	crew.tasks = []*crewTaskNode{tn}
	crew.taskByID["t1"] = tn
	crew.testAfterWorkerBgTaskCreated = func() {
		crew.mu.Lock()
		crew.closed = true
		crew.mu.Unlock()
	}

	taskMgr := ag.ensureAgentTaskManager()
	capBefore := taskMgr.AvailableSlots()

	_, err := crew.startWorkerForTask(context.Background(), crewDispatchSpec{
		TaskID:       "t1",
		AgentID:      "codex",
		WorktreeMode: protocol.AgentCrewWorktreeCurrent,
	})
	if err == nil || crewErrCode(err, "") != "crew_closed" {
		t.Fatalf("expected crew_closed error, got %v", err)
	}
	if capAfter := taskMgr.AvailableSlots(); capAfter != capBefore {
		t.Fatalf("bgTask slot leaked on closed-crew worker startup: remaining=%d want=%d", capAfter, capBefore)
	}
	bgTask, ok := taskMgr.Get("crew-slot-leak-w1")
	if !ok {
		t.Fatal("expected created bgTask to be recorded in taskMgr")
	}
	bgTask.mu.Lock()
	st := bgTask.summary.Status
	bgTask.mu.Unlock()
	if st != protocol.AgentTaskStatusCancelled {
		t.Fatalf("bgTask status = %s, want cancelled", st)
	}
}

// Finding 7b: Direct taskMgr.CancelTask on a Crew worker revokes its capability
// token and wakes an idle coordinator when no other workers remain running.
func TestHostCRCrewDirectWorkerCancelRevokesTokenAndWakesCoordinator(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}

	var coordTurn atomic.Int32
	coordWakePrompt := make(chan string, 1)
	w1EnvCh := make(chan map[string]string, 1)
	w1Aborted := make(chan struct{})

	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			if coordTurn.Add(1) == 1 {
				planFile := filepath.Join(t.TempDir(), "plan.json")
				_ = os.WriteFile(planFile, []byte(`[{"task_id":"t1","title":"Solo Worker","spec":"Work"}]`), 0o600)
				runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
				return agentcli.StreamRunResult{ConversationID: "conv-direct-cancel"}, nil
			}
			select {
			case coordWakePrompt <- req.Prompt:
			default:
			}
			return agentcli.StreamRunResult{ConversationID: "conv-direct-cancel"}, nil
		}
		w1EnvCh <- req.OrchEnv
		<-ctx.Done()
		close(w1Aborted)
		return agentcli.StreamRunResult{Cancelled: true}, ctx.Err()
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "dc-1", CrewID: "crew-direct-w1",
		AgentID: "codex", Cwd: wsDir, Prompt: "Direct worker cancel test",
	})
	w1Env := <-w1EnvCh

	// Wait until coordinator finished Turn 1 and entered waiting_workers.
	crew, ok := ag.ensureAgentCrewManager().Get("crew-direct-w1")
	if !ok {
		t.Fatal("crew not registered")
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		crew.mu.Lock()
		waiting := !crew.coordRunning && crew.summary.Status == protocol.AgentCrewStatusWaitingWorkers
		crew.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for coordinator to enter waiting_workers")
		}
		runtime.Gosched()
	}

	// Cancel worker bgTask directly via taskMgr.CancelTask (bypassing handleAgentTaskCancel).
	if _, err := ag.ensureAgentTaskManager().CancelTask("crew-direct-w1-w1", ownerSess.id, false); err != nil {
		t.Fatalf("direct CancelTask(crew-direct-w1-w1): %v", err)
	}
	select {
	case <-w1Aborted:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not abort after direct CancelTask")
	}

	select {
	case wakePrompt := <-coordWakePrompt:
		if !strings.Contains(wakePrompt, "worker_stopped") && !strings.Contains(wakePrompt, "was stopped") {
			t.Fatalf("coordinator wake prompt missing worker_stopped notice: %s", wakePrompt)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("idle coordinator was not woken after direct worker CancelTask")
	}

	// Worker capability token MUST be revoked!
	if code, out, _ := runOrchCLIInProcess(w1Env, "--json", "note", "post-cancel"); code == 0 {
		t.Fatalf("revoked worker token unexpectedly succeeded: %s", out)
	}
}

// Finding 7c: watchDiskPolicyLoop reloads even with identical mtime, wakes idle
// coordinator from waiting_workers when policy disables its sole worker, and
// fails closed by cancelling active crews when policy JSON cannot be loaded.
func TestHostCRCrewDiskPolicyWatchSameMtimeIdleWakeAndFailClosed(t *testing.T) {
	origInterval := agentPolicyWatchInterval
	agentPolicyWatchInterval = 10 * time.Millisecond
	t.Cleanup(func() { agentPolicyWatchInterval = origInterval })

	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{
		{ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0], Enabled: true, Available: true, SupportsStream: true},
		{ID: "claude", Name: "Claude", Kind: agentcli.KindClaude, BinaryPath: os.Args[0], Enabled: true, Available: true, SupportsStream: true},
	}

	var coordTurn atomic.Int32
	coordWakeCh := make(chan string, 2)
	claudeStarted := make(chan struct{})
	claudeAborted := make(chan struct{})

	ag, ownerSess, getSent, notify := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			if coordTurn.Add(1) == 1 {
				planFile := filepath.Join(t.TempDir(), "plan.json")
				_ = os.WriteFile(planFile, []byte(`[{"task_id":"t-cl","title":"Claude Only","spec":"S","agent_id":"claude"}]`), 0o600)
				runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
				return agentcli.StreamRunResult{ConversationID: "conv-pol-fc"}, nil
			}
			select {
			case coordWakeCh <- req.Prompt:
			default:
			}
			// Keep Turn 2 alive until policy error cancels the crew.
			<-ctx.Done()
			return agentcli.StreamRunResult{Cancelled: true}, ctx.Err()
		}
		close(claudeStarted)
		<-ctx.Done()
		close(claudeAborted)
		return agentcli.StreamRunResult{Cancelled: true}, ctx.Err()
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "fc-1", CrewID: "crew-pol-fc",
		AgentID: "codex", Cwd: wsDir, Prompt: "Policy same-mtime and fail-closed test",
	})
	<-claudeStarted

	crew, _ := ag.ensureAgentCrewManager().Get("crew-pol-fc")
	deadline := time.Now().Add(8 * time.Second)
	for {
		crew.mu.Lock()
		waiting := !crew.coordRunning && crew.summary.Status == protocol.AgentCrewStatusWaitingWorkers
		crew.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for coordinator to enter waiting_workers")
		}
		runtime.Gosched()
	}

	// 1. Disable claude on disk while pinning the EXACT SAME mtime!
	polPath := ag.effectiveAgentPolicyPath()
	origInfo, err := os.Stat(polPath)
	if err != nil {
		t.Fatal(err)
	}
	origMtime := origInfo.ModTime()
	pol, err := ag.loadAgentCLIPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if err := pol.SetAgentEnabled("claude", false); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(polPath, pol); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(polPath, origMtime, origMtime); err != nil {
		t.Fatal(err)
	}

	select {
	case <-claudeAborted:
	case <-time.After(5 * time.Second):
		t.Fatal("same-mtime policy edit did not stop disallowed claude worker")
	}
	select {
	case wakePrompt := <-coordWakeCh:
		if !strings.Contains(wakePrompt, "policy_revoked") {
			t.Fatalf("coordinator wake prompt missing policy_revoked escalation: %s", wakePrompt)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("idle coordinator in waiting_workers was not woken after sole worker disabled by policy")
	}

	// 2. Corrupt policy JSON on disk (again preserving exact mtime) -> MUST fail closed and cancel active crew!
	if err := os.WriteFile(polPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(polPath, origMtime, origMtime); err != nil {
		t.Fatal(err)
	}
	waitNotifyMsg(t, getSent, notify, "fail-closed crew cancelled snapshot", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgCrewSnapshot && m.Crew != nil && m.Crew.Status == protocol.AgentCrewStatusCancelled
	})
}

// Finding 7d: mergeMu serialization, subdirectory reuse in
// ensureIntegrationWorktree, closed/terminal guard before ReadyToApply, and
// MergeClean validation in applyCrewIntegration.
func TestHostCRCrewMergeSerializationSubdirReuseAndMergeCleanValidation(t *testing.T) {
	t.Run("ensureIntegrationWorktree_preserves_subdir_on_reuse", func(t *testing.T) {
		repoRoot := initCrewGitRepo(t, map[string]string{
			"services/api/main.go": "package api\n",
		})
		subCwd := filepath.Join(repoRoot, "services", "api")
		agents := []agentcli.DetectedAgent{{
			ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
			Enabled: true, Available: true, SupportsStream: true,
		}}
		ag, ownerSess, _, _ := newTestCrewHarness(t, repoRoot, agents, nil, nil)
		runCtx, runCancel := context.WithCancel(ag.backgroundContext())
		defer runCancel()
		crew := &managedCrewRun{
			mgr:            ag.ensureAgentCrewManager(),
			id:             "crew-subdir",
			summary:        protocol.AgentCrewRunSummary{CrewID: "crew-subdir", Cwd: subCwd, BaseRef: "HEAD", Status: protocol.AgentCrewStatusPlanning},
			taskByID:       make(map[string]*crewTaskNode),
			workerByID:     make(map[string]*crewWorkerNode),
			workerInbox:    make(map[string][]agentcli.OrchMailItem),
			mailLookup:     make(map[string]crewMailOrigin),
			subscribers:    map[*liveSession]struct{}{ownerSess: {}},
			ownerSessionID: ownerSess.id,
			realCwd:        subCwd,
			allowedRoots:   []string{repoRoot},
			ctx:            runCtx,
			cancel:         runCancel,
		}
		defer crew.discardCrew()

		// Concurrent calls serialized by mergeMu must create only 1 integration worktree
		// and both calls (initial + reuse) must return the services/api subdirectory!
		type res struct {
			intPath string
			runCwd  string
			err     error
		}
		results := make([]res, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				p, _, rc, err := crew.ensureIntegrationWorktree(context.Background())
				results[idx] = res{intPath: p, runCwd: rc, err: err}
			}(i)
		}
		wg.Wait()
		for i, r := range results {
			if r.err != nil {
				t.Fatalf("call %d ensureIntegrationWorktree failed: %v", i, r.err)
			}
			wantSub := filepath.Join(r.intPath, "services", "api")
			if !agentPathsEqual(r.runCwd, wantSub) {
				t.Fatalf("call %d runCwd = %q, want subdir %q", i, r.runCwd, wantSub)
			}
		}
		if !agentPathsEqual(results[0].intPath, results[1].intPath) {
			t.Fatalf("concurrent ensureIntegrationWorktree created two worktrees: %q vs %q", results[0].intPath, results[1].intPath)
		}
	})

	t.Run("applyCrewIntegration_validates_merge_when_MergeClean_false", func(t *testing.T) {
		wsDir := initCrewGitRepo(t, map[string]string{"shared.txt": "base\n"})
		agents := []agentcli.DetectedAgent{{
			ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
			Enabled: true, Available: true, SupportsStream: true,
		}}
		conflictReady := make(chan struct{})
		ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(_ context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
			if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
				_, stOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "status")
				var st agentcli.OrchRPCResponse
				_ = json.Unmarshal([]byte(stOut), &st)
				if st.Crew == nil || len(st.Crew.Tasks) == 0 {
					planPath := filepath.Join(t.TempDir(), "plan.json")
					_ = os.WriteFile(planPath, []byte(`[
						{"task_id":"m1","title":"Edit A","spec":"A"},
						{"task_id":"m2","title":"Edit B","spec":"B"}
					]`), 0o600)
					runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planPath)
					return agentcli.StreamRunResult{ConversationID: "conv-mc"}, nil
				}
				if st.Crew.Tasks[0].Status == protocol.AgentCrewTaskStatusCompleted && st.Crew.Tasks[1].Status == protocol.AgentCrewTaskStatusCompleted {
					select {
					case <-conflictReady:
					default:
						close(conflictReady)
					}
				}
				return agentcli.StreamRunResult{ConversationID: "conv-mc"}, nil
			}
			val := "BRANCH_B\n"
			if strings.Contains(req.Prompt, "Task ID: m1") {
				val = "BRANCH_A\n"
			}
			_ = os.WriteFile(filepath.Join(req.Cwd, "shared.txt"), []byte(val), 0o644)
			runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "done")
			return agentcli.StreamRunResult{ConversationID: "conv-w"}, nil
		})

		ownerSess.handleAgentCrewStart(protocol.AgentMessage{
			Type: protocol.AgentMsgCrewStart, RequestID: "mc-1", CrewID: "crew-mc",
			AgentID: "codex", Cwd: wsDir, Prompt: "MergeClean false validation test",
		})
		select {
		case <-conflictReady:
		case <-time.After(30 * time.Second):
			t.Fatal("timed out waiting for conflicting workers to complete")
		}

		crew, _ := ag.ensureAgentCrewManager().Get("crew-mc")
		defer crew.discardCrew()
		// Pre-create IntegrationPath WITHOUT running a clean merge (MergeClean == false, ConflictFiles == nil).
		if _, _, _, err := crew.ensureIntegrationWorktree(context.Background()); err != nil {
			t.Fatalf("ensureIntegrationWorktree: %v", err)
		}
		crew.mu.Lock()
		crew.summary.MergeClean = false
		crew.summary.ConflictFiles = nil
		crew.mu.Unlock()

		// applyCrewIntegration MUST NOT blindly apply an unmerged IntegrationPath!
		if _, err := crew.applyCrewIntegration(context.Background(), ownerSess.id); err == nil || !strings.Contains(err.Error(), "conflict") {
			t.Fatalf("expected applyCrewIntegration to detect conflict when MergeClean=false, got err=%v", err)
		}

		// Also verify cancelled crew never transitions back to ReadyToApply in runCrewIntegrationMerge.
		crew.forceCancelInternal("cancelled for terminal guard check", false)
		if _, err := crew.runCrewIntegrationMerge(context.Background(), nil); err == nil {
			t.Fatal("expected runCrewIntegrationMerge on cancelled crew to fail")
		}
		crew.mu.Lock()
		finalStatus := crew.summary.Status
		crew.mu.Unlock()
		if finalStatus != protocol.AgentCrewStatusCancelled {
			t.Fatalf("cancelled crew status mutated to %s", finalStatus)
		}
	})
}
