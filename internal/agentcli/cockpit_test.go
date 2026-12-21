package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestWorkspaceFilePreviewAndSearch(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realDir, "src", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realDir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "src", "main.go"), []byte("package main\nfunc main() {\n\tprintln(\"hello\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "node_modules", "pkg", "index.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "bin.dat"), []byte{0x00, 0x01, 0x02, 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := ReadWorkspaceFilePreview(realDir, "src/main.go", 2, 2)
	if err != nil {
		t.Fatalf("ReadWorkspaceFilePreview failed: %v", err)
	}
	if preview.StartLine != 2 || preview.EndLine != 3 || preview.TotalLines != 4 || preview.Language != "go" {
		t.Fatalf("unexpected preview metadata: %+v", preview)
	}
	if !strings.Contains(preview.Content, "func main()") {
		t.Fatalf("unexpected preview content: %q", preview.Content)
	}

	if _, err := ReadWorkspaceFilePreview(realDir, "bin.dat", 1, 10); err != ErrBinaryFile {
		t.Fatalf("expected ErrBinaryFile, got %v", err)
	}
	if _, err := ReadWorkspaceFilePreview(realDir, "../escape.txt", 1, 10); err == nil {
		t.Fatal("expected path traversal error")
	}

	matches, err := SearchWorkspaceFiles(realDir, "main", 20)
	if err != nil {
		t.Fatalf("SearchWorkspaceFiles failed: %v", err)
	}
	if len(matches) == 0 || matches[0].Path != "src/main.go" {
		t.Fatalf("unexpected search matches: %+v", matches)
	}
	for _, m := range matches {
		if strings.Contains(m.Path, "node_modules") {
			t.Fatalf("search leaked skipped dir: %+v", m)
		}
	}
}

func TestGitDiffRevertAndCheckpointTimeMachine(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", realDir}, args...)...)
		cmd.Env = stripGitRepoOverrideEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(realDir, "app.go"), []byte("package app\nconst V = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "app.go")
	runGit("commit", "-m", "initial")

	// Pre-existing untracked file must survive checkpoint rollback.
	if err := os.WriteFile(filepath.Join(realDir, "notes.txt"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cp, err := CreateGitCheckpoint(ctx, realDir, "cp-1")
	if err != nil {
		t.Fatalf("CreateGitCheckpoint failed: %v", err)
	}
	if cp == nil {
		t.Fatal("expected non-nil checkpoint")
	}

	// Simulate an Agent turn modifying app.go and creating temp_new.go.
	if err := os.WriteFile(filepath.Join(realDir, "app.go"), []byte("package app\nconst V = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "temp_new.go"), []byte("package app\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	diff, err := GitDiff(ctx, realDir, "")
	if err != nil {
		t.Fatalf("GitDiff failed: %v", err)
	}
	if !diff.IsGitRepo || diff.TotalFiles < 2 {
		t.Fatalf("unexpected diff summary: %+v", diff)
	}

	// Verify checkpoint did not pollute stash list.
	stashOut, _, _, _ := runGitCommand(ctx, realDir, "stash", "list")
	if strings.TrimSpace(stashOut) != "" {
		t.Fatalf("checkpoint polluted git stash list: %q", stashOut)
	}

	rb, err := RollbackGitCheckpoint(ctx, cp)
	if err != nil {
		t.Fatalf("RollbackGitCheckpoint failed: %v", err)
	}
	if len(rb.RestoredFiles) == 0 || len(rb.RemovedFiles) == 0 {
		t.Fatalf("expected restored and removed files in %+v", rb)
	}
	appBytes, _ := os.ReadFile(filepath.Join(realDir, "app.go"))
	if !strings.Contains(string(appBytes), "const V = 1") {
		t.Fatalf("app.go not restored: %s", appBytes)
	}
	if _, err := os.Stat(filepath.Join(realDir, "temp_new.go")); !os.IsNotExist(err) {
		t.Fatalf("temp_new.go should have been removed")
	}
	if _, err := os.Stat(filepath.Join(realDir, "notes.txt")); err != nil {
		t.Fatalf("pre-existing untracked notes.txt should be preserved: %v", err)
	}

	// Single file revert test.
	if err := os.WriteFile(filepath.Join(realDir, "app.go"), []byte("package app\nconst V = 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := GitRevertFile(ctx, realDir, "app.go"); err != nil {
		t.Fatalf("GitRevertFile failed: %v", err)
	}
	appBytes, _ = os.ReadFile(filepath.Join(realDir, "app.go"))
	if !strings.Contains(string(appBytes), "const V = 1") {
		t.Fatalf("app.go not reverted: %s", appBytes)
	}
}

func TestApprovalGateAndBroker(t *testing.T) {
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, "accept-edits", "run unit tests"); need {
		t.Fatal("normal prompt under balanced should not require approval")
	}
	if req, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, "accept-edits", "git push --force origin main"); !need || req.Risk != protocol.AgentRiskHigh {
		t.Fatalf("expected high risk approval for force push, got %+v need=%v", req, need)
	}
	if req, need := EvaluateRunApproval(protocol.AgentApprovalPolicyStrict, "accept-edits", "edit foo.go"); !need || req.Reason != "strict_policy_mutating_run" {
		t.Fatalf("expected strict policy approval, got %+v need=%v", req, need)
	}
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyStrict, "plan", "inspect foo.go"); need {
		t.Fatal("plan mode under strict should not require approval")
	}
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, "full-auto", "check version"); need {
		t.Fatal("explicit full-auto under balanced should not add redundant pre-run approval")
	}
	if _, need := EvaluateRunApproval(protocol.AgentApprovalPolicyBalanced, "approve-for-me", "check version"); need {
		t.Fatal("explicit approve-for-me under balanced should not add redundant pre-run approval")
	}

	medCLI := protocol.AgentApprovalRequest{
		Action: "cli_permission",
		Risk:   protocol.AgentRiskMedium,
		Options: []protocol.AgentApprovalOption{
			{ID: "accept", Label: "Allow once", Decision: protocol.AgentApprovalAllowOnce},
			{ID: "amend_1", Label: "Always allow", Decision: protocol.AgentApprovalAllowAlways},
			{ID: "decline", Label: "Deny", Decision: protocol.AgentApprovalDeny},
		},
	}
	highCLI := medCLI
	highCLI.Risk = protocol.AgentRiskHigh

	if !ShouldAutoApproveInteractiveRequest("approve-for-me", protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("approve-for-me must auto-approve medium cli_permission")
	}
	if !ShouldAutoApproveInteractiveRequest("full-auto", protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("full-auto must auto-approve medium cli_permission")
	}
	if !ShouldAutoApproveInteractiveRequest("workspace-write", protocol.AgentApprovalPolicySafeAuto, medCLI) {
		t.Fatal("safe_auto policy must auto-approve medium cli_permission")
	}
	if ShouldAutoApproveInteractiveRequest("workspace-write", protocol.AgentApprovalPolicyBalanced, medCLI) {
		t.Fatal("workspace-write under balanced must still prompt manually")
	}
	if ShouldAutoApproveInteractiveRequest("approve-for-me", protocol.AgentApprovalPolicySafeAuto, highCLI) {
		t.Fatal("high-risk cli_permission must always require manual confirmation")
	}
	if dec, optID := SelectAutoApproveOption(medCLI); dec != protocol.AgentApprovalAllowOnce || optID != "accept" {
		t.Fatalf("SelectAutoApproveOption = (%q, %q), want (allow_once, accept)", dec, optID)
	}

	broker := NewApprovalBroker()
	req := protocol.AgentApprovalRequest{
		ID:     "apr-1",
		Action: "agent_run",
		Title:  "Force push",
		Reason: "force_push",
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		if _, err := broker.Resolve("apr-1", protocol.AgentApprovalAllowSession); err != nil {
			t.Errorf("Resolve failed: %v", err)
		}
	}()
	dec, err := broker.Request(context.Background(), req, nil)
	if err != nil || dec != protocol.AgentApprovalAllowSession {
		t.Fatalf("Request = (%q, %v), want allow_session", dec, err)
	}
	// Second identical reason should be auto-allowed by session cache.
	req2 := req
	req2.ID = "apr-2"
	dec2, err := broker.Request(context.Background(), req2, nil)
	if err != nil || dec2 != protocol.AgentApprovalAllowSession {
		t.Fatalf("expected cached allow_session, got (%q, %v)", dec2, err)
	}
}

func TestCrossReviewParsingAndPicker(t *testing.T) {
	detected := []DetectedAgent{
		{ID: "codex", Name: "Codex", BinaryPath: "/usr/bin/codex", Enabled: true, Available: true, SupportsStream: true},
		{ID: "claude", Name: "Claude", BinaryPath: "/usr/bin/claude", Enabled: true, Available: true, SupportsStream: true},
	}
	reviewer, err := PickCrossReviewAgent(detected, "", "codex")
	if err != nil || reviewer.ID != "claude" {
		t.Fatalf("PickCrossReviewAgent = (%+v, %v), want claude", reviewer, err)
	}

	raw := "Here is my review:\n```json\n{\"summary\":\"Found 1 issue\",\"findings\":[{\"severity\":\"high\",\"file\":\"main.go\",\"line\":10,\"title\":\"Race\",\"detail\":\"Unprotected map\",\"suggestion\":\"Use mutex\"}]}\n```"
	res := ParseReviewResult(reviewer, raw, 150)
	if res.Summary != "Found 1 issue" || len(res.Findings) != 1 || res.Findings[0].Severity != "high" {
		t.Fatalf("unexpected ParseReviewResult: %+v", res)
	}
}

func TestGitDiffAndReviewResultStrictlyUnder56KiB(t *testing.T) {
	// Large single-file diff (> 100 KiB) must be clamped so AgentMsgGitDiffResult < 56 KiB.
	if _, err := exec.LookPath("git"); err == nil {
		dir := t.TempDir()
		realDir, _ := filepath.EvalSymlinks(dir)
		runCleanGit := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-C", realDir}, args...)...)
			cmd.Env = stripGitRepoOverrideEnv(os.Environ())
			_ = cmd.Run()
		}
		runCleanGit("init")
		runCleanGit("config", "user.email", "a@b.c")
		runCleanGit("config", "user.name", "A")
		var big1, big2 strings.Builder
		for i := 0; i < 1500; i++ {
			fmt.Fprintf(&big1, "old line %d padding padding padding padding padding\n", i)
			fmt.Fprintf(&big2, "new line %d padding padding padding padding padding\n", i)
		}
		_ = os.WriteFile(filepath.Join(realDir, "big.txt"), []byte(big1.String()), 0o600)
		runCleanGit("add", "big.txt")
		runCleanGit("commit", "-m", "init")
		_ = os.WriteFile(filepath.Join(realDir, "big.txt"), []byte(big2.String()), 0o600)

		diff, err := GitDiff(context.Background(), realDir, "")
		if err != nil {
			t.Fatalf("GitDiff failed: %v", err)
		}
		wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
			Type:    protocol.AgentMsgGitDiffResult,
			GitDiff: &diff,
		})
		if err != nil {
			t.Fatalf("MarshalAgentMessage(git_diff_result) failed: %v", err)
		}
		if len(wire) >= 56*1024 {
			t.Fatalf("git_diff_result size %d >= 56 KiB", len(wire))
		}
	}

	// 50 large review findings must be capped so AgentMsgReviewResult < 56 KiB.
	type rawOut struct {
		Summary  string                        `json:"summary"`
		Findings []protocol.AgentReviewFinding `json:"findings"`
	}
	ro := rawOut{Summary: strings.Repeat("S", 3000)}
	for i := 0; i < 50; i++ {
		ro.Findings = append(ro.Findings, protocol.AgentReviewFinding{
			ID:         fmt.Sprintf("f-%d", i),
			Severity:   "high",
			File:       "file.go",
			Line:       i + 1,
			Title:      strings.Repeat("T", 500),
			Detail:     strings.Repeat("D", 2000),
			Suggestion: strings.Repeat("G", 1000),
		})
	}
	b, _ := json.Marshal(ro)
	res := ParseReviewResult(DetectedAgent{ID: "claude", Name: "Claude"}, string(b), 100)
	wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:   protocol.AgentMsgReviewResult,
		Review: &res,
	})
	if err != nil {
		t.Fatalf("MarshalAgentMessage(review_result) failed: %v", err)
	}
	if len(wire) >= 56*1024 {
		t.Fatalf("review_result size %d >= 56 KiB", len(wire))
	}
}

func TestReadWorkspaceFilePreviewResolvesBareBasenameInsideWorkspace(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		realDir = dir
	}
	nested := filepath.Join(realDir, "frontend", "src", "studio", "DataSyncStudioApprovalModal.tsx")
	if err := os.MkdirAll(filepath.Dir(nested), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nested, []byte("export const Modal = () => null;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := ReadWorkspaceFilePreview(realDir, "DataSyncStudioApprovalModal.tsx", 1, 50)
	if err != nil {
		t.Fatalf("expected bare basename to resolve nested workspace file, got err=%v", err)
	}
	if preview.Path != "frontend/src/studio/DataSyncStudioApprovalModal.tsx" || !strings.Contains(preview.Content, "export const Modal") {
		t.Fatalf("unexpected resolved preview: %+v", preview)
	}

	// Path traversal must remain rejected.
	if _, err := ReadWorkspaceFilePreview(realDir, "../escape.txt", 1, 50); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
}
