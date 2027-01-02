package agentapp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestOrchSubcommandEntrypointSubprocessHelper(t *testing.T) {
	if os.Getenv("DESKPEER_TEST_AGENTAPP_ORCH_ENTRY") == "1" {
		// Exercises internal/agentapp.Run("orch", ...) early intercept before lock/daemon!
		idx := -1
		for i, a := range os.Args {
			if a == "--" && i+1 < len(os.Args) {
				idx = i + 1
				break
			}
		}
		if idx > 0 {
			Run(os.Args[idx:])
		}
		return
	}

	wsDir := initCrewGitRepo(t, nil)
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	subprocVerified := make(chan struct{})
	_, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(ctx context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOrchSubcommandEntrypointSubprocessHelper$", "--", "orch", "--json", "status")
		env := append(os.Environ(), "DESKPEER_TEST_AGENTAPP_ORCH_ENTRY=1")
		for k, v := range req.OrchEnv {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("subprocess Run(orch status) failed: %v (%s)", err, string(out))
		}
		var resp agentcli.OrchRPCResponse
		if jErr := json.Unmarshal(out, &resp); jErr != nil || !resp.OK || resp.Crew == nil || resp.Crew.CrewID != "crew-subproc" {
			t.Errorf("unexpected subprocess orch status output: err=%v resp=%+v raw=%s", jErr, resp, string(out))
		}
		close(subprocVerified)
		return agentcli.StreamRunResult{ConversationID: "conv-sub"}, nil
	})
	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "sp-1", CrewID: "crew-subproc",
		AgentID: "codex", Cwd: wsDir, Prompt: "Verify subprocess orch entrypoint",
	})
	select {
	case <-subprocVerified:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for subprocess orch status verification")
	}
}

func TestAgentCrewMergeConflictDetectionAndDiscard(t *testing.T) {
	wsDir := initCrewGitRepo(t, map[string]string{"shared.txt": "line-base\n"})
	agents := []agentcli.DetectedAgent{{
		ID: "codex", Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: os.Args[0],
		Enabled: true, Available: true, SupportsStream: true,
	}}
	conflictChecked := make(chan struct{})

	ag, ownerSess, _, _ := newTestCrewHarness(t, wsDir, agents, nil, func(_ context.Context, req agentcli.StreamRunRequest) (agentcli.StreamRunResult, error) {
		if req.OrchEnv[agentcli.OrchEnvRole] == protocol.AgentCrewRoleCoordinator {
			_, stOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "status")
			var st agentcli.OrchRPCResponse
			_ = json.Unmarshal([]byte(stOut), &st)
			if st.Crew == nil || len(st.Crew.Tasks) == 0 {
				planPath := filepath.Join(t.TempDir(), "conflict-plan.json")
				_ = os.WriteFile(planPath, []byte(`[
					{"task_id":"c1","title":"Edit A","spec":"Write A"},
					{"task_id":"c2","title":"Edit B","spec":"Write B"}
				]`), 0o600)
				runOrchCLIInProcess(req.OrchEnv, "fanout", "--plan-file", planPath)
				return agentcli.StreamRunResult{ConversationID: "conv-cf"}, nil
			}
			if st.Crew.Tasks[0].Status == protocol.AgentCrewTaskStatusCompleted && st.Crew.Tasks[1].Status == protocol.AgentCrewTaskStatusCompleted {
				_, mOut, _ := runOrchCLIInProcess(req.OrchEnv, "--json", "merge-check")
				var mResp agentcli.OrchRPCResponse
				_ = json.Unmarshal([]byte(mOut), &mResp)
				if mResp.MergeReport == nil || mResp.MergeReport.Clean || len(mResp.MergeReport.ConflictFiles) == 0 {
					t.Errorf("expected conflict on shared.txt, got %+v", mResp.MergeReport)
				}
				close(conflictChecked)
			}
			return agentcli.StreamRunResult{ConversationID: "conv-cf"}, nil
		}
		val := "CONFLICT_B\n"
		if strings.Contains(req.Prompt, "Task ID: c1") {
			val = "CONFLICT_A\n"
		}
		_ = os.WriteFile(filepath.Join(req.Cwd, "shared.txt"), []byte(val), 0o644)
		runOrchCLIInProcess(req.OrchEnv, "done", "--outcome", "succeeded", "--summary", "Edited shared.txt")
		return agentcli.StreamRunResult{ConversationID: "conv-w"}, nil
	})

	ownerSess.handleAgentCrewStart(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewStart, RequestID: "cf-1", CrewID: "crew-cf",
		AgentID: "codex", Cwd: wsDir, Prompt: "Conflict test",
	})
	select {
	case <-conflictChecked:
	case <-time.After(35 * time.Second):
		t.Fatal("timed out waiting for conflict merge-check")
	}

	ownerSess.handleAgentCrewAction(protocol.AgentMessage{
		Type: protocol.AgentMsgCrewAction, CrewID: "crew-cf", CrewAction: protocol.AgentCrewActionDiscard,
	})
	wts, err := agentcli.ListTaskWorktreesInRoots(context.Background(), wsDir, []string{wsDir})
	if err != nil || len(wts) != 0 {
		t.Fatalf("expected discard to clean up all crew worktrees, got len=%d err=%v", len(wts), err)
	}
	crew, _ := ag.ensureAgentCrewManager().Get("crew-cf")
	crew.mu.Lock()
	if crew.summary.Status != protocol.AgentCrewStatusCancelled {
		t.Fatalf("expected cancelled after discard, got %s", crew.summary.Status)
	}
	crew.mu.Unlock()
}
