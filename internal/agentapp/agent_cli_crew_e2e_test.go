package agentapp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func initCrewGitRepo(t *testing.T, extraFiles map[string]string) string {
	t.Helper()
	rawDir := t.TempDir()
	wsDir, err := filepath.EvalSymlinks(rawDir)
	if err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = wsDir
		if out, gErr := cmd.CombinedOutput(); gErr != nil {
			t.Fatalf("git %v failed: %v (%s)", args, gErr, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@deskpeer.local")
	runGit("config", "user.name", "DeskPeer Test")
	runGit("config", "core.autocrlf", "false")

	if err := os.WriteFile(filepath.Join(wsDir, "README.md"), []byte("# Demo Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, content := range extraFiles {
		full := filepath.Join(wsDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")
	return wsDir
}

func TestAgentCrewEndToEndDAGWorktreeMergeGatesApprovalsSteerAndApply(t *testing.T) {
	wsDir := initCrewGitRepo(t, map[string]string{
		".gitignore":       ".env.local\n",
		".worktreeinclude": ".env.local\n",
	})
	if err := os.WriteFile(filepath.Join(wsDir, ".env.local"), []byte("FEATURE_FLAG=enabled\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true, DefaultMode: agentcli.ModeAsk,
	}}

	var coordTurn atomic.Int32
	var w1Turns atomic.Int32
	var w2Turns atomic.Int32
	var w3Turns atomic.Int32
	w3SteerReady := make(chan string, 1)
	readyToApplyCh := make(chan struct{})
	var readyOnce sync.Once

	ag, ownerSess, getSent, sentNotify := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		role := req.OrchEnv[agentcli.OrchEnvRole]
		if role == protocol.AgentCrewRoleCoordinator {
			turn := coordTurn.Add(1)
			_, stOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "status")
			var st agentcli.OrchRPCResponse
			_ = json.Unmarshal([]byte(stOut), &st)

			switch turn {
			case 1:
				planPath := filepath.Join(t.TempDir(), "plan.json")
				planJSON := `[
					{"task_id":"t-alpha","title":"Alpha module","spec":"Write alpha.txt","agent_id":"auto","keep_open":true},
					{"task_id":"t-beta","title":"Beta module","spec":"Write beta.txt","agent_id":"auto"},
					{"task_id":"t-gamma","title":"Gamma verifier","spec":"Write gamma.txt after alpha+beta","deps":["t-alpha","t-beta"]}
				]`
				_ = os.WriteFile(planPath, []byte(planJSON), 0o600)
				code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planPath)
				if code != 0 {
					t.Errorf("Turn 1 fanout failed: %s", stderr)
				}
				return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil

			default:
				if strings.Contains(req.Prompt, "What header for beta?") {
					for _, line := range strings.Split(req.Prompt, "\n") {
						if strings.Contains(line, "kind=ask") && strings.Contains(line, "What header for beta?") {
							if idx := strings.Index(line, "[id="); idx >= 0 {
								rest := line[idx+4:]
								mailID, _, _ := strings.Cut(rest, " ")
								mailID = strings.Trim(mailID, "]:")
								code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "reply", "--id", mailID, "--body", "BETA_V2")
								if code != 0 {
									t.Errorf("orch reply failed: %s", stderr)
								}
								break
							}
						}
					}
					return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil
				}
				if st.Crew == nil {
					return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil
				}
				if len(st.Crew.Gates) == 0 && st.Crew.Tasks[2].Status == protocol.AgentCrewTaskStatusReady {
					code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "gate-ask-user", "--question", "Include telemetry in gamma?", "--options", "Yes,No")
					if code != 0 {
						t.Errorf("gate-ask-user failed: %s", stderr)
					}
					return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil
				}
				if len(st.Crew.Gates) == 1 && st.Crew.Gates[0].Status == protocol.AgentCrewGateStatusResolved && st.Crew.Tasks[2].Status == protocol.AgentCrewTaskStatusReady {
					alphaDispatch := st.Crew.Tasks[0].AssignedDispatchID
					if code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "send", "--to", alphaDispatch, "--body", "Append FOLLOWUP_OK to alpha.txt"); code != 0 {
						t.Errorf("orch send to dormant worker failed: %s", stderr)
					}
					code, wkOut, stderr := runOrchCLIInProcess(req.OrchEnv, "--json", "worker-start", "--task", "t-gamma")
					if code != 0 {
						t.Errorf("worker-start t-gamma failed: %s", stderr)
					}
					var wkResp agentcli.OrchRPCResponse
					_ = json.Unmarshal([]byte(wkOut), &wkResp)
					if wkResp.Worker != nil {
						select {
						case w3SteerReady <- wkResp.Worker.DispatchID:
						default:
						}
					}
					return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil
				}

				allDone := true
				for _, tk := range st.Crew.Tasks {
					if tk.Status != protocol.AgentCrewTaskStatusCompleted {
						allDone = false
					}
				}
				if allDone {
					if code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "merge-check"); code != 0 {
						t.Errorf("merge-check failed: %s", stderr)
					}
					if code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "merge-run"); code != 0 {
						t.Errorf("merge-run failed: %s", stderr)
					}
					if code, _, stderr := runOrchCLIInProcess(req.OrchEnv, "finish", "--summary", "Alpha, Beta, and Gamma integrated cleanly."); code != 0 {
						t.Errorf("orch finish failed: %s", stderr)
					}
					readyOnce.Do(func() { close(readyToApplyCh) })
				}
				return agentcli.StreamRunResult{ConversationID: "conv-coord-e2e"}, nil
			}
		}

		switch {
		case strings.Contains(req.Prompt, "Task ID: t-alpha") || req.ConversationID == "conv-alpha":
			if req.OnEvent != nil {
				req.OnEvent(protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-alpha"})
			}
			if w1Turns.Add(1) == 1 {
				envBytes, rErr := os.ReadFile(filepath.Join(req.Cwd, ".env.local"))
				if rErr != nil || !strings.Contains(string(envBytes), "FEATURE_FLAG=enabled") {
					t.Errorf("expected .worktreeinclude .env.local in worker worktree %s: err=%v", req.Cwd, rErr)
				}
				if req.OnApproval != nil {
					dec, _, aErr := req.OnApproval(ctx, protocol.AgentApprovalRequest{
						ID: "apr-alpha-1", Action: "cli_permission", Title: "Run migration check", Risk: protocol.AgentRiskHigh, Reason: "high_risk_tool",
					})
					if aErr != nil || dec != protocol.AgentApprovalAllowOnce {
						t.Errorf("expected user approval allow_once, got dec=%q err=%v", dec, aErr)
					}
				}
				_ = os.WriteFile(filepath.Join(req.Cwd, "alpha.txt"), []byte("ALPHA_V1\n"), 0o644)
				runOrchCLIInProcess(req.OrchEnv, "note", "Alpha v1 written")
				runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "Created alpha.txt")
				return agentcli.StreamRunResult{ConversationID: "conv-alpha"}, nil
			}
			if req.ConversationID != "conv-alpha" {
				t.Errorf("expected dormant reopen on conv-alpha, got %q", req.ConversationID)
			}
			prev, _ := os.ReadFile(filepath.Join(req.Cwd, "alpha.txt"))
			_ = os.WriteFile(filepath.Join(req.Cwd, "alpha.txt"), append(prev, []byte("FOLLOWUP_OK\n")...), 0o644)
			runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "Updated alpha.txt with FOLLOWUP_OK")
			return agentcli.StreamRunResult{ConversationID: "conv-alpha"}, nil

		case strings.Contains(req.Prompt, "Task ID: t-beta") || req.ConversationID == "conv-beta":
			if req.OnEvent != nil {
				req.OnEvent(protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-beta"})
			}
			if w2Turns.Add(1) == 1 {
				runOrchCLIInProcess(req.OrchEnv, "ask", "--question", "What header for beta?", "--options", "BETA_V1,BETA_V2")
				return agentcli.StreamRunResult{ConversationID: "conv-beta"}, nil
			}
			if !strings.Contains(req.Prompt, "BETA_V2") {
				t.Errorf("expected Coordinator reply BETA_V2 in woken worker prompt, got:\n%s", req.Prompt)
			}
			_ = os.WriteFile(filepath.Join(req.Cwd, "beta.txt"), []byte("BETA_V2\n"), 0o644)
			runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "Created beta.txt with BETA_V2")
			return agentcli.StreamRunResult{ConversationID: "conv-beta"}, nil

		default:
			if req.OnEvent != nil {
				req.OnEvent(protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: "conv-gamma"})
			}
			if w3Turns.Add(1) == 1 {
				if !strings.Contains(req.Prompt, "t-alpha") || !strings.Contains(req.Prompt, "BETA_V2") {
					t.Errorf("expected upstream dependency context in t-gamma prompt:\n%s", req.Prompt)
				}
				if !strings.Contains(req.Prompt, "STEER_TELEMETRY_ON") {
					<-ctx.Done()
					return agentcli.StreamRunResult{ConversationID: "conv-gamma", Cancelled: true}, ctx.Err()
				}
			}
			if !strings.Contains(req.Prompt, "STEER_TELEMETRY_ON") {
				t.Errorf("expected mid-turn steer prompt STEER_TELEMETRY_ON, got:\n%s", req.Prompt)
			}
			_ = os.WriteFile(filepath.Join(req.Cwd, "gamma.txt"), []byte("GAMMA_STEERED\n"), 0o644)
			runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "Created gamma.txt after steer")
			return agentcli.StreamRunResult{ConversationID: "conv-gamma"}, nil
		}
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "e2e-start", CrewID: "crew-e2e",
		AgentID: "codex", Cwd: wsDir, Prompt: "Build Alpha, Beta, and Gamma",
		Mode: agentcli.ModeAsk, MaxParallel: 4,
	})

	waitForSent := func(desc string, match func(protocol.AgentMessage) bool) {
		t.Helper()
		timer := time.NewTimer(35 * time.Second)
		defer timer.Stop()
		for {
			for _, m := range getSent() {
				if match(m) {
					return
				}
			}
			select {
			case <-sentNotify:
			case <-timer.C:
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}

	waitForSent("worker PendingApproval apr-alpha-1 in AgentMsgCrewSnapshot", func(m protocol.AgentMessage) bool {
		if m.Type != protocol.AgentMsgCrewSnapshot || m.Crew == nil {
			return false
		}
		for _, wk := range m.Crew.Workers {
			if wk.PendingApproval != nil && wk.PendingApproval.ID == "apr-alpha-1" {
				if m.Crew.NeedsYouCount < 1 {
					t.Fatalf("expected NeedsYouCount >= 1 when worker has PendingApproval, got %d", m.Crew.NeedsYouCount)
				}
				ownerSess.handleAgentApprovalDecision(protocol.AgentMessage{
					Type: protocol.AgentMsgApprovalDecision, ApprovalID: "apr-alpha-1", Decision: protocol.AgentApprovalAllowOnce,
				})
				return true
			}
		}
		return false
	})

	waitForSent("Coordinator open AgentCrewGate in AgentMsgCrewSnapshot", func(m protocol.AgentMessage) bool {
		if m.Type == protocol.AgentMsgCrewSnapshot && m.Crew != nil && len(m.Crew.Gates) > 0 && m.Crew.Gates[0].Status == protocol.AgentCrewGateStatusOpen {
			ownerSess.handleAgentCrewGateResolve(protocol.AgentMessage{
				Type: protocol.AgentMsgCrewGateResolve, CrewID: "crew-e2e", GateID: m.Crew.Gates[0].GateID, Message: "Yes",
			})
			return true
		}
		return false
	})

	select {
	case gammaDispatch := <-w3SteerReady:
		ownerSess.handleAgentCrewSend(protocol.AgentMessage{
			Type: protocol.AgentMsgCrewSend, CrewID: "crew-e2e", DispatchID: gammaDispatch, Prompt: "STEER_TELEMETRY_ON", Interrupt: true,
		})
	case <-time.After(35 * time.Second):
		t.Fatal("timed out waiting for t-gamma worker launch")
	}

	select {
	case <-readyToApplyCh:
	case <-time.After(35 * time.Second):
		t.Fatal("timed out waiting for Crew ready_to_apply")
	}

	taskList := ag.ensureAgentTaskManager().ListForSession(ownerSess.id, false)
	foundCrewWorkerTask := false
	for _, ts := range taskList {
		if ts.CrewID == "crew-e2e" && ts.CrewRole != "" && ts.DispatchID != "" {
			foundCrewWorkerTask = true
		}
	}
	if !foundCrewWorkerTask {
		t.Fatalf("expected AgentTaskSummary to populate CrewID/DispatchID/CrewRole: %+v", taskList)
	}

	for _, f := range []string{"alpha.txt", "beta.txt", "gamma.txt"} {
		if _, sErr := os.Stat(filepath.Join(wsDir, f)); !os.IsNotExist(sErr) {
			t.Fatalf("main workspace file %s was modified before apply_integration!", f)
		}
	}

	crew, _ := ag.ensureAgentCrewManager().Get("crew-e2e")
	crew.mu.Lock()
	var keepOpenWT, reclaimWT, keepOpenDispatch string
	for _, wn := range crew.workers {
		if wn.data.KeepOpen {
			keepOpenWT, keepOpenDispatch = wn.data.WorktreePath, wn.data.DispatchID
		} else if wn.data.WorktreePath != "" {
			reclaimWT = wn.data.WorktreePath
		}
	}
	crew.mu.Unlock()

	ownerSess.handleAgentCrewAction(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewAction, RequestID: "apply-1", CrewID: "crew-e2e", CrewAction: protocol.AgentCrewActionApplyIntegration,
	})

	crew.mu.Lock()
	finalSnap := crew.snapshotLocked()
	crew.mu.Unlock()
	if finalSnap.Status != protocol.AgentCrewStatusApplied || finalSnap.CheckpointID == "" {
		t.Fatalf("expected status=applied and non-empty CheckpointID, got %+v", finalSnap)
	}
	for name, want := range map[string]string{
		"alpha.txt": "ALPHA_V1\nFOLLOWUP_OK\n",
		"beta.txt":  "BETA_V2\n",
		"gamma.txt": "GAMMA_STEERED\n",
	} {
		got, rErr := os.ReadFile(filepath.Join(wsDir, name))
		normGot := strings.ReplaceAll(string(got), "\r\n", "\n")
		if rErr != nil || normGot != want {
			t.Fatalf("file %s after apply_integration: got %q (err=%v), want %q", name, normGot, rErr, want)
		}
	}
	if reclaimWT != "" {
		if _, sErr := os.Stat(reclaimWT); !os.IsNotExist(sErr) {
			t.Fatalf("expected non-keep_open worktree %s to be reclaimed after apply", reclaimWT)
		}
	}
	if keepOpenWT != "" {
		ownerSess.handleAgentCrewAction(protocol.AgentMessage{
			Type: protocol.AgentMsgCrewAction, CrewID: "crew-e2e", DispatchID: keepOpenDispatch, CrewAction: protocol.AgentCrewActionRelease,
		})
		if _, sErr := os.Stat(keepOpenWT); !os.IsNotExist(sErr) {
			t.Fatalf("expected released keep_open worktree %s to be removed", keepOpenWT)
		}
	}

	ownerSess.handleAgentRollbackCheckpoint(protocol.AgentMessage{
		Type: protocol.AgentMsgRollbackCheckpoint, RequestID: "rb-1", Cwd: wsDir, CheckpointID: finalSnap.CheckpointID,
	})
	for _, f := range []string{"alpha.txt", "beta.txt", "gamma.txt"} {
		if _, sErr := os.Stat(filepath.Join(wsDir, f)); !os.IsNotExist(sErr) {
			t.Fatalf("expected %s to be removed by post-apply checkpoint rollback", f)
		}
	}
}
