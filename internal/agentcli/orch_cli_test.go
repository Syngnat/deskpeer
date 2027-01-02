package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestValidateOrchLoopbackURLSecurity(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:41234/orch",
		"http://127.0.0.1:8080/v1/rpc",
		"http://[::1]:55123/orch",
	}
	for _, u := range valid {
		if _, err := ValidateOrchLoopbackURL(u); err != nil {
			t.Fatalf("expected valid loopback URL %q, got %v", u, err)
		}
	}

	invalid := []string{
		"",
		"https://127.0.0.1:41234/orch",
		"file:///etc/passwd",
		"http://localhost:41234/orch",
		"http://0.0.0.0:41234/orch",
		"http://192.168.1.50:41234/orch",
		"http://10.0.0.2:41234/orch",
		"http://example.com:41234/orch",
		"http://127.0.0.1@evil.com:41234/orch",
		"http://127.0.0.1/orch",
		"http://127.0.0.1:0/orch",
		"http://127.0.0.1:70000/orch",
	}
	for _, u := range invalid {
		if _, err := ValidateOrchLoopbackURL(u); err == nil {
			t.Fatalf("expected ValidateOrchLoopbackURL(%q) to fail", u)
		}
	}
}

func TestRunOrchSubcommandCoordinatorAndWorkerActions(t *testing.T) {
	const wantToken = "secret-orch-tok-123"
	var (
		mu       sync.Mutex
		received []OrchRPCRequest
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotAuth := r.Header.Get("Authorization"); gotAuth != "Bearer "+wantToken {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(OrchRPCResponse{OK: false, Error: "bad token"})
			return
		}
		var req OrchRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		received = append(received, req)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(OrchRPCResponse{
			OK:      true,
			Action:  req.Action,
			Message: "ok:" + req.Action,
			Crew: &protocol.AgentCrewRunSummary{
				CrewID: req.CrewID,
				Status: protocol.AgentCrewStatusWaitingWorkers,
			},
			MergeReport: &WorktreeMergeReport{Clean: true, ChangedFiles: 2, Additions: 18, Deletions: 3},
		})
	}))
	defer srv.Close()

	baseEnv := []string{
		OrchEnvURL + "=" + srv.URL + "/orch",
		OrchEnvToken + "=" + wantToken,
		OrchEnvCrewID + "=crew-77",
		OrchEnvDispatchID + "=disp-coord",
		OrchEnvRole + "=coordinator",
	}

	// --help exits 0 without hitting RPC.
	var helpOut, errBuf bytes.Buffer
	if code := RunOrchSubcommand([]string{"--help"}, nil, &helpOut, &errBuf); code != 0 {
		t.Fatalf("expected --help exit 0, got %d", code)
	}
	if !strings.Contains(helpOut.String(), "fanout") || !strings.Contains(helpOut.String(), "merge-run") {
		t.Fatalf("unexpected help output:\n%s", helpOut.String())
	}

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.md")
	_ = os.WriteFile(specPath, []byte("Implement OAuth PKCE refresh with unit tests"), 0o600)
	planPath := filepath.Join(tmpDir, "plan.json")
	_ = os.WriteFile(planPath, []byte(`[
		{"title":"Backend PKCE","spec":"Add verifier","agent":"codex","worktree":"new-child","label":"pkce-api","keep_open":true},
		{"task":"t-existing","agent_id":"claude","worktree_mode":"integration"}
	]`), 0o600)
	bodyPath := filepath.Join(tmpDir, "body.txt")
	_ = os.WriteFile(bodyPath, []byte("Use virtual clock per L-108"), 0o600)
	sumPath := filepath.Join(tmpDir, "summary.md")
	_ = os.WriteFile(sumPath, []byte("All 3 slices merged cleanly and verified."), 0o600)

	invocations := [][]string{
		{"status", "--json"},
		{"agents"},
		{"task-create", "--title", "Auth slice", "--spec-file", specPath, "--deps", "t0,t1", "--agent", "codex", "--role", "builder"},
		{"task-list", "--ready"},
		{"task-update", "--id", "t2", "--status", "completed", "--result", "Done"},
		{"worker-start", "--task", "t2", "--agent", "codex", "--model", "gpt-5.4", "--worktree", "new-child", "--label", "auth-w", "--keep-open", "--retry-of", "d-old"},
		{"fanout", "--plan-file", planPath},
		{"send", "--to", "d1", "--body-file", bodyPath, "--interrupt"},
		{"reply", "--id", "ask-1", "--body-file", bodyPath},
		{"worker-read", "--dispatch", "d1", "--limit", "50"},
		{"worker-stop", "--dispatch", "d1"},
		{"worker-release", "--dispatch", "d1"},
		{"merge-check", "--worktrees", "d1,d2"},
		{"merge-run", "--worktrees", "d1,d2"},
		{"gate-ask-user", "--question", "Drop v1 endpoint?", "--options", "Keep v1,Drop v1"},
		{"finish", "--summary-file", sumPath},
		{"note", "Tests passing (12/12)"},
		{"ask", "--question", "Should errors wrap ErrNotFound?", "--options", "Yes,No"},
		{"done", "--outcome", "succeeded", "--summary-file", sumPath},
		{"inbox"},
	}

	for _, args := range invocations {
		var outB, errB bytes.Buffer
		if code := RunOrchSubcommand(args, baseEnv, &outB, &errB); code != 0 {
			t.Fatalf("RunOrchSubcommand(%v) exited %d: stderr=%s", args, code, errB.String())
		}
		if args[0] == "status" {
			var parsed OrchRPCResponse
			if err := json.Unmarshal(outB.Bytes(), &parsed); err != nil || !parsed.OK || parsed.Crew == nil {
				t.Fatalf("expected valid status --json response, got err=%v body=%s", err, outB.String())
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != len(invocations) {
		t.Fatalf("expected %d RPC calls, got %d", len(invocations), len(received))
	}
	if tc := received[2]; tc.Action != OrchActionTaskCreate || tc.Spec != "Implement OAuth PKCE refresh with unit tests" || len(tc.Deps) != 2 {
		t.Fatalf("unexpected task-create RPC payload: %+v", tc)
	}
	if fo := received[6]; fo.Action != OrchActionFanout || len(fo.Plan) != 2 || fo.Plan[0].AgentID != "codex" || fo.Plan[1].TaskID != "t-existing" {
		t.Fatalf("unexpected fanout RPC payload: %+v", fo)
	}
	if nt := received[16]; nt.Action != OrchActionNote || nt.Text != "Tests passing (12/12)" {
		t.Fatalf("unexpected note RPC payload: %+v", nt)
	}

	// Overlong note (> 500 chars) must fail CLI validation with exit code 2.
	if code := RunOrchSubcommand([]string{"note", strings.Repeat("x", OrchMaxNoteRunes+1)}, baseEnv, &helpOut, &errBuf); code != 2 {
		t.Fatalf("expected >500 char note to exit 2, got %d", code)
	}

	// Non-loopback DESKPEER_ORCH_URL must be refused with exit code 1.
	badEnv := []string{
		OrchEnvURL + "=http://192.168.1.99:9000/orch",
		OrchEnvToken + "=" + wantToken,
	}
	if code := RunOrchSubcommand([]string{"status"}, badEnv, &helpOut, &errBuf); code != 1 {
		t.Fatalf("expected non-loopback URL to exit 1, got %d", code)
	}
}

func TestOrchPreamblesContainZeroPollingAndWorktreeDiscipline(t *testing.T) {
	coord := BuildCoordinatorPreamble(CoordinatorPreambleParams{
		CrewID:          "crew-1",
		Objective:       "Refactor billing and notifications",
		WorkspaceCwd:    "/work/app",
		BaseRef:         "abc1234",
		IntegrationPath: "/work/app/.deskpeer-worktrees/crew-integration",
		MaxParallel:     4,
		AllowedAgents: []protocol.AgentDescriptor{
			{ID: "claude", Name: "Claude Code", DefaultModel: "claude-sonnet-4-6"},
			{ID: "codex", Name: "Codex", DefaultModel: "gpt-5.4"},
		},
	})
	for _, needle := range []string{"ZERO POLLING", "END YOUR TURN IMMEDIATELY", "fanout --plan-file", "merge-run", "gate-ask-user", "finish"} {
		if !strings.Contains(coord, needle) {
			t.Fatalf("Coordinator preamble missing %q:\n%s", needle, coord)
		}
	}

	worker := BuildWorkerDispatchPreamble(WorkerDispatchPreambleParams{
		CrewID:        "crew-1",
		DispatchID:    "d-1",
		TaskID:        "t-1",
		Label:         "billing-api",
		Role:          protocol.AgentCrewRoleBuilder,
		Title:         "Update invoice webhook",
		Spec:          "Validate HMAC signature",
		WorktreePath:  "/work/app/.deskpeer-worktrees/codex-billing-1",
		Branch:        "deskpeer-wt/codex-billing-1",
		PriorAttempts: 1,
	})
	for _, needle := range []string{"billing-api", "Retry Attempt: #2", "note", "done --outcome succeeded"} {
		if !strings.Contains(worker, needle) {
			t.Fatalf("Worker preamble missing %q:\n%s", needle, worker)
		}
	}

	wakeup := BuildCoordinatorWakeupPrompt(CoordinatorWakeupParams{
		CrewID: "crew-1",
		Reason: "worker_asked_question",
		Events: []string{"Worker d-1 finished (+42/-5)"},
		Inbox:  []OrchMailItem{{ID: "ask-9", From: "d-2", Kind: "ask", Body: "Which table name?", Options: []string{"invoices", "billing_invoices"}}},
		Snapshot: &protocol.AgentCrewRunSummary{
			CrewID: "crew-1",
			Status: protocol.AgentCrewStatusWakingBrain,
			Tasks:  []protocol.AgentCrewTask{{TaskID: "t-2", Title: "Migration", Status: protocol.AgentCrewTaskStatusFailed, FailureCount: 2, CircuitBroken: true}},
		},
	})
	for _, needle := range []string{"worker_asked_question", "ask-9", "[CIRCUIT-BROKEN]", "merge-run"} {
		if !strings.Contains(wakeup, needle) {
			t.Fatalf("Wakeup prompt missing %q:\n%s", needle, wakeup)
		}
	}
}

func TestOrchChildHelper(t *testing.T) {
	if os.Getenv("GO_WANT_ORCH_CHILD_HELPER") == "" && os.Getenv(OrchEnvToken) == "" {
		return
	}
	// Only run child emitter when explicitly invoked as a helper subprocess via -test.run=^TestOrchChildHelper$.
	foundExactFlag := false
	for _, a := range os.Args {
		if strings.Contains(a, "^TestOrchChildHelper$") {
			foundExactFlag = true
			break
		}
	}
	if !foundExactFlag {
		return
	}
	payload := map[string]string{
		"orch_token":  os.Getenv(OrchEnvToken),
		"orch_url":    os.Getenv(OrchEnvURL),
		"orch_crew":   os.Getenv(OrchEnvCrewID),
		"host_secret": os.Getenv("DESKPEER_INTERNAL_HOST_SECRET"),
		"ld_preload":  os.Getenv("LD_PRELOAD"),
		"evil_extra":  os.Getenv("EVIL_EXTRA_ENV"),
	}
	raw, _ := json.Marshal(payload)
	fmt.Println(string(raw))
	os.Exit(0)
}

func TestOrchEnvAllowlistAfterSanitizeAndWarmCodexIsolation(t *testing.T) {
	// 1. Verify console-user env transform strips ambient DESKPEER_* secrets first
	// and injects ONLY allowlisted DESKPEER_ORCH_* variables.
	rawConsoleEnv := []string{
		"PATH=/usr/bin",
		"HOME=/Users/alice",
		"DESKPEER_INTERNAL_HOST_SECRET=top-secret",
		"DESKPEER_ORCH_TOKEN=stale-ambient-token",
	}
	orchOverlay := map[string]string{
		OrchEnvToken:              "fresh-dispatch-token",
		OrchEnvURL:                "http://127.0.0.1:45678/orch",
		OrchEnvCrewID:             "crew-abc",
		"DESKPEER_TURN_SECRET":    "must-not-pass",
		"LD_PRELOAD":              "/tmp/evil.so",
		"EVIL_EXTRA_ENV":          "forbidden",
		OrchEnvRole:               "bad\ninjection",
		OrchEnvDispatchID:         "disp-1",
	}
	merged, err := prepareConsoleUserProcessEnv(rawConsoleEnv, []string{"/opt/bin"}, applyOrchEnvOverlay(orchOverlay))
	if err != nil {
		t.Fatalf("prepareConsoleUserProcessEnv: %v", err)
	}
	mergedMap := make(map[string]string, len(merged))
	for _, kv := range merged {
		if k, v, ok := strings.Cut(kv, "="); ok {
			mergedMap[k] = v
		}
	}
	if mergedMap[OrchEnvToken] != "fresh-dispatch-token" || mergedMap[OrchEnvDispatchID] != "disp-1" {
		t.Fatalf("expected allowlisted OrchEnv in merged env, got %+v", mergedMap)
	}
	for _, forbidden := range []string{"DESKPEER_INTERNAL_HOST_SECRET", "DESKPEER_TURN_SECRET", "LD_PRELOAD", "EVIL_EXTRA_ENV", OrchEnvRole} {
		if v, exists := mergedMap[forbidden]; exists {
			t.Fatalf("expected %s to be stripped/rejected, got %q", forbidden, v)
		}
	}

	// 2. End-to-end Runner.RunStream child process check across OSes.
	t.Setenv("DESKPEER_INTERNAL_HOST_SECRET", "host-secret-should-be-stripped")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	workDir := t.TempDir()
	runner := NewRunner()
	defer runner.Close()

	var streamText strings.Builder
	_, err = runner.RunStream(context.Background(), StreamRunRequest{
		Agent: DetectedAgent{
			ID:             "custom-orch-probe",
			Kind:           KindCustom,
			CustomMode:     CustomModePromptFlag,
			BinaryPath:     exe,
			PromptArgs:     []string{"-test.run=^TestOrchChildHelper$", "--"},
			Enabled:        true,
			Available:      true,
			SupportsStream: true,
		},
		Cwd:          workDir,
		AllowedRoots: []string{workDir},
		Prompt:       "probe",
		OrchEnv:      orchOverlay,
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTextDelta {
				streamText.WriteString(ev.Text)
			}
		},
	})
	if err != nil {
		t.Fatalf("RunStream custom probe: %v", err)
	}
	var childSaw map[string]string
	for _, line := range strings.Split(streamText.String(), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &childSaw) == nil {
			break
		}
	}
	if childSaw["orch_token"] != "fresh-dispatch-token" || childSaw["orch_crew"] != "crew-abc" {
		t.Fatalf("child did not receive allowlisted OrchEnv: %+v (raw=%q)", childSaw, streamText.String())
	}
	if childSaw["host_secret"] != "" || childSaw["ld_preload"] != "" || childSaw["evil_extra"] != "" {
		t.Fatalf("child leaked non-allowlisted env: %+v", childSaw)
	}

	// 3. Verify warm codex app-server pool is strictly bypassed when OrchEnv is non-empty
	// so two dispatches never share a stale DESKPEER_ORCH_TOKEN.
	fakeCodexBin := buildFakeCodexAppServerBinary(t)
	runCodexTurn := func(tok string) string {
		var out strings.Builder
		_, cErr := runner.RunStream(context.Background(), StreamRunRequest{
			Agent: DetectedAgent{
				ID:             KindCodex,
				Kind:           KindCodex,
				Name:           "Codex",
				BinaryPath:     fakeCodexBin,
				Enabled:        true,
				Available:      true,
				SupportsStream: true,
				Capabilities:   CLICapabilities{Probed: true, CodexAppServer: true},
			},
			Cwd:          workDir,
			AllowedRoots: []string{workDir},
			Prompt:       "echo token",
			OrchEnv: map[string]string{
				OrchEnvToken: tok,
			},
			OnApproval: func(context.Context, protocol.AgentApprovalRequest) (string, string, error) {
				return protocol.AgentApprovalAllowOnce, "", nil
			},
			OnEvent: func(ev protocol.AgentStreamEvent) {
				if ev.Kind == protocol.AgentEventTextDelta {
					out.WriteString(ev.Text)
				}
			},
		})
		if cErr != nil {
			t.Fatalf("RunStream codex app-server (%s): %v", tok, cErr)
		}
		return strings.TrimSpace(out.String())
	}

	got1 := runCodexTurn("dispatch-token-1")
	if runner.HasWarmSession() {
		t.Fatal("expected Runner NOT to park warm codex app-server when OrchEnv is set")
	}
	got2 := runCodexTurn("dispatch-token-2")
	if got1 != "TOKEN=dispatch-token-1" || got2 != "TOKEN=dispatch-token-2" {
		t.Fatalf("expected isolated per-dispatch tokens, got turn1=%q turn2=%q", got1, got2)
	}
}

func buildFakeCodexAppServerBinary(t *testing.T) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not in PATH")
	}
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "main.go")
	const src = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	tok := os.Getenv("DESKPEER_ORCH_TOKEN")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var msg map[string]any
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		id, hasID := msg["id"]
		method, _ := msg["method"].(string)
		if !hasID {
			continue
		}
		switch method {
		case "initialize":
			reply(id, map[string]any{"userAgent": "fake-codex"})
		case "thread/start", "thread/resume":
			reply(id, map[string]any{"thread": map[string]any{"id": "thr-1"}})
		case "turn/start":
			reply(id, map[string]any{"turn": map[string]any{"id": "turn-1"}})
			notify("item/agentMessage/delta", map[string]any{"delta": "TOKEN=" + tok})
			notify("turn/completed", map[string]any{"turn": map[string]any{"id": "turn-1", "status": "completed"}})
		case "thread/unsubscribe":
			reply(id, map[string]any{})
		}
	}
}

func reply(id any, res any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": res})
	fmt.Println(string(b))
}

func notify(method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	fmt.Println(string(b))
}
`
	if err := os.WriteFile(srcFile, []byte(src), 0o600); err != nil {
		t.Fatalf("write fake codex main.go: %v", err)
	}
	binName := "fake-codex"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	outBin := filepath.Join(srcDir, binName)
	cmd := exec.Command(goBin, "build", "-o", outBin, srcFile)
	if out, bErr := cmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build fake codex binary: %v\n%s", bErr, string(out))
	}
	return outBin
}
