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

func TestAgentCrewCoalescedWakeOnMailAndZeroTokenSleepVirtualClock(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	vClock := newVirtualCrewClock(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}

	var coordTurns atomic.Int32
	var wakeupPrompts sync.Map
	coordTurn1Done := make(chan struct{})
	coordWake2Done := make(chan struct{})
	w3Hold := make(chan struct{})
	defer close(w3Hold)

	var wEnvsMu sync.Mutex
	wEnvs := make(map[string]map[string]string)
	wHold := map[string]chan struct{}{
		"w1": make(chan struct{}),
		"w2": make(chan struct{}),
		"w3": w3Hold,
	}

	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, vClock, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			turn := coordTurns.Add(1)
			if turn == 1 {
				planFile := filepath.Join(t.TempDir(), "plan.json")
				_ = os.WriteFile(planFile, []byte(`[
					{"task_id":"t1","title":"W1","spec":"S1"},
					{"task_id":"t2","title":"W2","spec":"S2"},
					{"task_id":"t3","title":"W3","spec":"S3"}
				]`), 0o600)
				code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planFile)
				if code != 0 {
					t.Errorf("fanout failed: %s", stderr)
				}
				return agentcli.StreamRunResult{ConversationID: "conv-brain-saved"}, nil
			}
			wakeupPrompts.Store(turn, req.Prompt)
			if req.ConversationID != "conv-brain-saved" {
				t.Errorf("expected wakeup on saved conversationID conv-brain-saved, got %q", req.ConversationID)
			}
			if turn == 2 {
				close(coordWake2Done)
			}
			return agentcli.StreamRunResult{ConversationID: "conv-brain-saved"}, nil
		}

		dID := req.OrchEnv[agentcli.OrchEnvDispatchID]
		wEnvsMu.Lock()
		wEnvs[dID] = req.OrchEnv
		hold := wHold[dID]
		wEnvsMu.Unlock()
		select {
		case <-hold:
		case <-ctx.Done():
		}
		return agentcli.StreamRunResult{ConversationID: "conv-" + dID}, nil
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "coal-1", CrewID: "crew-coal",
		AgentID: "codex", Cwd: wsDir, Prompt: "Coalesce test",
	})

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		crew, ok := ag.ensureAgentCrewManager().Get("crew-coal")
		wEnvsMu.Lock()
		nWorkers := len(wEnvs)
		wEnvsMu.Unlock()
		if ok && nWorkers == 3 {
			crew.mu.Lock()
			st := crew.summary.Status
			running := crew.coordRunning
			crew.mu.Unlock()
			if st == protocol.AgentCrewStatusWaitingWorkers && !running {
				close(coordTurn1Done)
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-coordTurn1Done:
	default:
		t.Fatal("coordinator did not park in waiting_workers")
	}

	wEnvsMu.Lock()
	envW1 := wEnvs["w1"]
	envW2 := wEnvs["w2"]
	wEnvsMu.Unlock()

	if code, _, stderr := runOrchCLIInProcess(envW1, "note", "Halfway through W1"); code != 0 {
		t.Fatalf("note failed: %s", stderr)
	}
	vClock.Advance(5 * time.Second)
	if got := coordTurns.Load(); got != 1 {
		t.Fatalf("note must NOT wake Coordinator; coordTurns=%d", got)
	}

	if code, _, stderr := runOrchCLIInProcess(envW1, "ask", "--question", "Use snake_case?"); code != 0 {
		t.Fatalf("ask failed: %s", stderr)
	}
	vClock.Advance(300 * time.Millisecond)
	if got := coordTurns.Load(); got != 1 {
		t.Fatalf("Coordinator woke prematurely at 300ms; coordTurns=%d", got)
	}
	if code, _, stderr := runOrchCLIInProcess(envW2, "done", "--outcome", "succeeded", "--summary", "W2 done"); code != 0 {
		t.Fatalf("done failed: %s", stderr)
	}
	close(wHold["w2"])
	vClock.Advance(490 * time.Millisecond)
	if got := coordTurns.Load(); got != 1 {
		t.Fatalf("Coordinator woke before 800ms coalesce window; coordTurns=%d", got)
	}

	vClock.Advance(20 * time.Millisecond)
	select {
	case <-coordWake2Done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for coalesced Coordinator wakeup")
	}
	if got := coordTurns.Load(); got != 2 {
		t.Fatalf("expected exactly 1 coalesced wakeup (turn 2), got %d", got)
	}
	rawPrompt, _ := wakeupPrompts.Load(int32(2))
	promptStr, _ := rawPrompt.(string)
	if !strings.Contains(promptStr, "Use snake_case?") || !strings.Contains(promptStr, "W2 done") {
		t.Fatalf("coalesced wakeup prompt missing batched events:\n%s", promptStr)
	}
	close(wHold["w1"])
}

func TestAgentCrewCircuitBreakerFramingSheddingAndPolicyRevocation(t *testing.T) {
	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}

	circuitVerified := make(chan struct{})
	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(_ context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] != protocol.AgentCrewRoleCoordinator {
			return agentcli.StreamRunResult{ExitCode: 1}, nil
		}
		_, statusOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "status")
		var stResp agentcli.OrchRPCResponse
		_ = json.Unmarshal([]byte(statusOut), &stResp)
		if stResp.Crew == nil || len(stResp.Crew.Tasks) == 0 {
			_, createOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "task-create", "--title", "Flaky Task")
			var cResp agentcli.OrchRPCResponse
			_ = json.Unmarshal([]byte(createOut), &cResp)
			runOrchCLIInProcess(req.OrchEnv, "worker-start", "--task", cResp.Task.TaskID)
			return agentcli.StreamRunResult{ConversationID: "conv-cb"}, nil
		}
		tk := stResp.Crew.Tasks[0]
		if tk.FailureCount < 3 {
			runOrchCLIInProcess(req.OrchEnv, "worker-start", "--task", tk.TaskID, "--retry-of", tk.AssignedDispatchID)
			return agentcli.StreamRunResult{ConversationID: "conv-cb"}, nil
		}
		code, out, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "worker-start", "--task", tk.TaskID, "--retry-of", tk.AssignedDispatchID)
		if code == 0 || !strings.Contains(out, "circuit_broken") {
			t.Errorf("expected 4th worker-start to fail with circuit_broken, got code=%d out=%s", code, out)
		}
		close(circuitVerified)
		return agentcli.StreamRunResult{ConversationID: "conv-cb"}, nil
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "cb-1", CrewID: "crew-cb",
		AgentID: "codex", Cwd: wsDir, Prompt: "Test circuit breaker",
	})
	select {
	case <-circuitVerified:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for 3-strike circuit breaker verification")
	}

	bigNote := strings.Repeat("帧大小裁剪测试-", 250)
	var manyTasks []protocol.AgentCrewTask
	var manyWorkers []protocol.AgentCrewWorker
	for i := 0; i < 45; i++ {
		manyTasks = append(manyTasks, protocol.AgentCrewTask{
			TaskID: "t-" + string(rune('a'+(i%26))) + protocol.NewID()[:4],
			Title:  "Task title " + strings.Repeat("X", 90),
			Spec:   bigNote,
			Result: bigNote,
			Status: protocol.AgentCrewTaskStatusCompleted,
		})
		manyWorkers = append(manyWorkers, protocol.AgentCrewWorker{
			DispatchID:   "w-" + protocol.NewID()[:6],
			TaskID:       manyTasks[i].TaskID,
			AgentID:      "codex",
			Lifecycle:    protocol.AgentCrewWorkerLifecycleDormant,
			ProgressNote: bigNote,
			LatestMail:   bigNote,
		})
	}
	hugeCrew := protocol.AgentCrewRunSummary{
		CrewID:     "crew-huge",
		Objective:  bigNote,
		Status:     protocol.AgentCrewStatusWaitingWorkers,
		StatusNote: bigNote,
		Tasks:      manyTasks,
		Workers:    manyWorkers,
	}
	for _, msg := range []protocol.AgentMessage{
		{Type: protocol.AgentMsgCrewSnapshot, CrewID: "crew-huge", Crew: &hugeCrew},
		{Type: protocol.AgentMsgCrewListResult, OK: true, Crews: []protocol.AgentCrewRunSummary{hugeCrew, hugeCrew, hugeCrew}},
		{Type: protocol.AgentMsgCatalog, Catalog: &protocol.AgentCatalog{SupportsCrew: true, ActiveCrews: []protocol.AgentCrewRunSummary{hugeCrew, hugeCrew}}},
	} {
		frames := splitAgentMessageToFit(msg, agentSafeFrameBytes)
		if len(frames) != 1 || len(frames[0]) > agentSafeFrameBytes {
			t.Fatalf("expected 1 frame <= %d bytes for %s, got %d frames (%d bytes)", agentSafeFrameBytes, msg.Type, len(frames), len(frames[0]))
		}
		decoded, err := protocol.UnmarshalAgentMessage(frames[0])
		if err != nil || decoded.Type == protocol.AgentMsgError {
			t.Fatalf("shed frame for %s failed unmarshal or fell back to error: err=%v type=%s", msg.Type, err, decoded.Type)
		}
	}

	ag.ensureAgentCrewManager().CancelCrewsForPolicyChange(agentcli.Policy{Enabled: false}, []string{wsDir}, "", "")
	crew, _ := ag.ensureAgentCrewManager().Get("crew-cb")
	crew.mu.Lock()
	st := crew.summary.Status
	crew.mu.Unlock()
	if st != protocol.AgentCrewStatusCancelled {
		t.Fatalf("expected policy revocation to cancel crew, got status=%s", st)
	}
}
