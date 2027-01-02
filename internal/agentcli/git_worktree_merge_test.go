package agentcli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestCrewGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	runCrewTestGit(t, repo, "init")
	runCrewTestGit(t, repo, "config", "user.name", "Test User")
	runCrewTestGit(t, repo, "config", "user.email", "test@example.com")
	writeTestRepoFile(t, repo, "README.md", "# Demo\n")
	writeTestRepoFile(t, repo, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")
	writeTestRepoFile(t, repo, ".gitignore", ".env\n.env.local\nconfig/*.local.json\n")
	runCrewTestGit(t, repo, "add", "-A")
	runCrewTestGit(t, repo, "commit", "-m", "initial")
	return repo
}

func runCrewTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeTestRepoFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestBootstrapWorktreeIncludeCopiesSafeGlobsAndRejectsEscapes(t *testing.T) {
	repo := initTestCrewGitRepo(t)
	writeTestRepoFile(t, repo, ".env", "API_BASE=http://127.0.0.1:9000\n")
	writeTestRepoFile(t, repo, "config/app.local.json", `{"debug":true}`+"\n")
	writeTestRepoFile(t, repo, "packages/web/.env.local", "PORT=3001\n")
	writeTestRepoFile(t, repo, ".worktreeinclude", "# local configs\n.env\n.env.missing\nconfig/*.local.json\npackages/**/.env.local\n")

	ctx := context.Background()
	wt, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "codex", "auth-worker", "", []string{repo})
	if err != nil {
		t.Fatalf("CreateNamedTaskWorktreeInRoots: %v", err)
	}
	if !strings.Contains(wt.ID, "codex-auth-worker-") {
		t.Fatalf("expected named slug in worktree ID, got %q", wt.ID)
	}

	for _, rel := range []string{".env", "config/app.local.json", "packages/web/.env.local"} {
		got, rErr := os.ReadFile(filepath.Join(wt.Path, filepath.FromSlash(rel)))
		if rErr != nil {
			t.Fatalf("expected bootstrapped %s in worktree: %v", rel, rErr)
		}
		if len(got) == 0 {
			t.Fatalf("expected non-empty bootstrapped %s", rel)
		}
	}

	// Idempotent re-run must also succeed.
	if err := BootstrapWorktreeInclude(repo, wt.Path); err != nil {
		t.Fatalf("idempotent BootstrapWorktreeInclude: %v", err)
	}

	// Reject path traversal, absolute/UNC paths, .git, and .deskpeer-*.
	badPatterns := []string{
		"../outside.txt\n",
		"/etc/passwd\n",
		`\\server\share\secret.env` + "\n",
		".git/config\n",
		".deskpeer-attachments/leak.txt\n",
	}
	for _, pat := range badPatterns {
		writeTestRepoFile(t, repo, ".worktreeinclude", pat)
		if err := BootstrapWorktreeInclude(repo, wt.Path); err == nil {
			t.Fatalf("expected BootstrapWorktreeInclude to reject pattern %q", strings.TrimSpace(pat))
		}
	}

	// Reject > 1 MiB individual file.
	bigBlob := bytes.Repeat([]byte("a"), MaxWorktreeIncludeSingleFileBytes+1)
	if err := os.WriteFile(filepath.Join(repo, "huge.local"), bigBlob, 0o600); err != nil {
		t.Fatalf("write huge.local: %v", err)
	}
	writeTestRepoFile(t, repo, ".worktreeinclude", "huge.local\n")
	if err := BootstrapWorktreeInclude(repo, wt.Path); err == nil {
		t.Fatal("expected > 1 MiB file in .worktreeinclude to be rejected")
	}
	_ = os.Remove(filepath.Join(repo, "huge.local"))

	// Reject > 64 KiB .worktreeinclude manifest itself.
	oversizedManifest := strings.Repeat("# comment line padding\n", 4000)
	writeTestRepoFile(t, repo, ".worktreeinclude", oversizedManifest)
	if err := BootstrapWorktreeInclude(repo, wt.Path); err == nil {
		t.Fatal("expected > 64 KiB .worktreeinclude manifest to be rejected")
	}
}

func TestSnapshotPreviewAndIntegrateMultiWorktrees3Way(t *testing.T) {
	repo := initTestCrewGitRepo(t)
	ctx := context.Background()
	roots := []string{repo}
	baseSHA := runCrewTestGit(t, repo, "rev-parse", "HEAD")

	wtA, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "claude", "alpha", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wtA: %v", err)
	}
	wtB, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "codex", "beta", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wtB: %v", err)
	}
	wtInt, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "crew", "integration", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wtInt: %v", err)
	}

	// Clean untouched worktree must report hasChanges == false.
	if _, changed, sErr := SnapshotWorktreeCommit(ctx, wtA.Path); sErr != nil || changed {
		t.Fatalf("expected untouched wtA hasChanges=false, got changed=%v err=%v", changed, sErr)
	}

	// Worker A commits a change to Alpha() AND leaves an untracked file + hidden attachment.
	writeTestRepoFile(t, wtA.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 100\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")
	runCrewTestGit(t, wtA.Path, "add", "pkg/shared.go")
	runCrewTestGit(t, wtA.Path, "commit", "-m", "worker A update alpha")
	writeTestRepoFile(t, wtA.Path, "pkg/alpha_helper.go", "package pkg\n\nconst AlphaTag = \"a\"\n")
	writeTestRepoFile(t, wtA.Path, ".deskpeer-attachments/ignored.txt", "do not include\n")

	// Worker B leaves ONLY uncommitted edits to Beta() + an untracked file (no git commit!).
	writeTestRepoFile(t, wtB.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Beta() int {\n\treturn 200\n}\n")
	writeTestRepoFile(t, wtB.Path, "pkg/beta_helper.go", "package pkg\n\nconst BetaTag = \"b\"\n")

	// Zero-side-effect preview between wtA and wtB must succeed cleanly (3-way merge on shared.go!).
	preview, err := PreviewWorktreeMergeInRoots(ctx, repo, wtA.Path, wtB.Path, roots)
	if err != nil {
		t.Fatalf("PreviewWorktreeMergeInRoots(wtA, wtB): %v", err)
	}
	if !preview.Clean || len(preview.ConflictFiles) != 0 {
		t.Fatalf("expected clean 3-way preview, got %+v", preview)
	}

	// Verify wtB still has uncommitted diff for live UI inspection (zero side effect!).
	bDiff, err := GitDiffInRoots(ctx, wtB.Path, "", roots)
	if err != nil || bDiff.TotalFiles < 2 {
		t.Fatalf("expected wtB uncommitted git_diff preserved after preview, got files=%d err=%v", bDiff.TotalFiles, err)
	}

	// Integrate wtA and wtB into wtInt!
	report, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wtA.Path, wtB.Path}, roots)
	if err != nil {
		t.Fatalf("IntegrateWorktreesInRoots: %v", err)
	}
	if !report.Clean || len(report.AppliedBranches) != 2 || report.ChangedFiles != 3 {
		t.Fatalf("unexpected integration report: %+v", report)
	}

	mergedShared, err := os.ReadFile(filepath.Join(wtInt.Path, "pkg", "shared.go"))
	if err != nil {
		t.Fatalf("read merged shared.go: %v", err)
	}
	if !strings.Contains(string(mergedShared), "return 100") || !strings.Contains(string(mergedShared), "return 200") {
		t.Fatalf("expected both Alpha=100 and Beta=200 in 3-way merged shared.go:\n%s", string(mergedShared))
	}
	for _, wantFile := range []string{"pkg/alpha_helper.go", "pkg/beta_helper.go"} {
		if _, err := os.Stat(filepath.Join(wtInt.Path, filepath.FromSlash(wantFile))); err != nil {
			t.Fatalf("expected untracked worker file %s in integration worktree: %v", wantFile, err)
		}
	}
	if _, err := os.Stat(filepath.Join(wtInt.Path, ".deskpeer-attachments", "ignored.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected .deskpeer-attachments to be excluded from integration merge")
	}

	// Main repo working tree must remain completely untouched until explicit user apply!
	mainShared, _ := os.ReadFile(filepath.Join(repo, "pkg", "shared.go"))
	if strings.Contains(string(mainShared), "100") || strings.Contains(string(mainShared), "200") {
		t.Fatalf("expected main repo untouched during pre-integration merge, got:\n%s", string(mainShared))
	}
}

func TestWorktreeMergeConflictReportingAndClassicFallback(t *testing.T) {
	repo := initTestCrewGitRepo(t)
	ctx := context.Background()
	roots := []string{repo}
	baseSHA := runCrewTestGit(t, repo, "rev-parse", "HEAD")

	wt1, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "claude", "c1", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wt1: %v", err)
	}
	wt2, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "codex", "c2", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wt2: %v", err)
	}
	wtInt, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "crew", "integration", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wtInt: %v", err)
	}

	// Both workers edit the exact same line in pkg/shared.go differently.
	writeTestRepoFile(t, wt1.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 111\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")
	writeTestRepoFile(t, wt2.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 999\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")

	preview, err := PreviewWorktreeMergeInRoots(ctx, repo, wt1.Path, wt2.Path, roots)
	if err != nil {
		t.Fatalf("PreviewWorktreeMergeInRoots conflict: %v", err)
	}
	if preview.Clean || len(preview.ConflictFiles) != 1 || preview.ConflictFiles[0] != "pkg/shared.go" {
		t.Fatalf("expected conflict on pkg/shared.go, got %+v", preview)
	}

	// Also verify classic Git < 2.38 fallback directly against the snapshot commits.
	sha1, _, err := SnapshotWorktreeCommit(ctx, wt1.Path)
	if err != nil {
		t.Fatalf("snapshot wt1: %v", err)
	}
	sha2, _, err := SnapshotWorktreeCommit(ctx, wt2.Path)
	if err != nil {
		t.Fatalf("snapshot wt2: %v", err)
	}
	classicConflict, err := previewMergeClassicFallback(ctx, repo, sha1, sha2, []string{wt2.Branch})
	if err != nil {
		t.Fatalf("previewMergeClassicFallback: %v", err)
	}
	if classicConflict.Clean || len(classicConflict.ConflictFiles) != 1 || classicConflict.ConflictFiles[0] != "pkg/shared.go" {
		t.Fatalf("expected classic fallback conflict on pkg/shared.go, got %+v", classicConflict)
	}

	intReport, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wt1.Path, wt2.Path}, roots)
	if err != nil {
		t.Fatalf("IntegrateWorktreesInRoots conflict: %v", err)
	}
	if intReport.Clean || len(intReport.ConflictFiles) != 1 || intReport.ConflictFiles[0] != "pkg/shared.go" {
		t.Fatalf("expected integration report conflict on pkg/shared.go, got %+v", intReport)
	}
	if len(intReport.AppliedBranches) != 1 || intReport.AppliedBranches[0] != wt1.Branch {
		t.Fatalf("expected wt1 applied before wt2 conflicted, got %+v", intReport.AppliedBranches)
	}

	// Once wt2 resolves the conflict, re-running IntegrateWorktreesInRoots must reset wtInt and succeed cleanly!
	writeTestRepoFile(t, wt2.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Beta() int {\n\treturn 999\n}\n")
	cleanReport, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wt1.Path, wt2.Path}, roots)
	if err != nil {
		t.Fatalf("re-run IntegrateWorktreesInRoots: %v", err)
	}
	if !cleanReport.Clean || len(cleanReport.AppliedBranches) != 2 {
		t.Fatalf("expected clean re-integration after conflict resolution, got %+v", cleanReport)
	}
}

func TestIntegrateWorktreesWorktreeIncludeNoCollisionAndConflictAbortsCleanly(t *testing.T) {
	repo := initTestCrewGitRepo(t)
	ctx := context.Background()
	roots := []string{repo}

	// .env.local IS gitignored; config/unignored.json is NOT gitignored!
	// Both are listed in .worktreeinclude.
	writeTestRepoFile(t, repo, ".worktreeinclude", ".env.local\nconfig/unignored.json\n")
	runCrewTestGit(t, repo, "add", ".worktreeinclude")
	runCrewTestGit(t, repo, "commit", "-m", "add worktreeinclude")
	baseSHA := runCrewTestGit(t, repo, "rev-parse", "HEAD")

	// Untracked local files in repoRoot after commit:
	writeTestRepoFile(t, repo, ".env.local", "SECRET_KEY=from-root\n")
	writeTestRepoFile(t, repo, "config/unignored.json", `{"port":3000}`+"\n")

	wt1, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "claude", "inc1", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wt1: %v", err)
	}
	wt2, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "codex", "inc2", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wt2: %v", err)
	}
	wtInt, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "crew", "integration", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wtInt: %v", err)
	}

	// 1a. Multi-worker 3-way merge when .worktreeinclude contains a non-gitignored file:
	// wt1 edits Alpha() and wt2 edits Beta() (both carry bootstrapped config/unignored.json).
	// Old code failed before merge 1 with "untracked working tree files would be overwritten by merge".
	writeTestRepoFile(t, wt1.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 42\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")
	writeTestRepoFile(t, wt2.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Beta() int {\n\treturn 84\n}\n")

	rep, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wt1.Path, wt2.Path}, roots)
	if err != nil {
		t.Fatalf("IntegrateWorktreesInRoots with non-gitignored .worktreeinclude failed: %v", err)
	}
	if !rep.Clean || len(rep.AppliedBranches) != 2 {
		t.Fatalf("expected clean integration of 2 branches, got %+v", rep)
	}
	gotEnv, err := os.ReadFile(filepath.Join(wtInt.Path, ".env.local"))
	if err != nil || !strings.Contains(string(gotEnv), "SECRET_KEY=from-root") {
		t.Fatalf("expected missing gitignored .env.local bootstrapped into wtInt, got %q (err=%v)", string(gotEnv), err)
	}

	// 1b. Worker modifies non-gitignored .worktreeinclude file (port 3000 -> 9090):
	// post-merge BootstrapWorktreeIncludeSkipExisting must NOT overwrite merged 9090 with repoRoot's 3000!
	writeTestRepoFile(t, wt1.Path, "config/unignored.json", `{"port":9090}`+"\n")
	editRep, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wt1.Path}, roots)
	if err != nil || !editRep.Clean {
		t.Fatalf("IntegrateWorktreesInRoots(wt1 edited .worktreeinclude file) failed: rep=%+v err=%v", editRep, err)
	}
	gotJSON, err := os.ReadFile(filepath.Join(wtInt.Path, "config", "unignored.json"))
	if err != nil || !strings.Contains(string(gotJSON), "9090") {
		t.Fatalf("expected worker edit port=9090 preserved in wtInt (not overwritten by repoRoot 3000), got %q (err=%v)", string(gotJSON), err)
	}

	// Also verify auto-created integrationWT == "" path does not collide with untracked .worktreeinclude files.
	writeTestRepoFile(t, wt1.Path, "config/unignored.json", `{"port":3000}`+"\n")
	autoRep, err := IntegrateWorktreesInRoots(ctx, repo, "", []string{wt1.Path, wt2.Path}, roots)
	if err != nil || !autoRep.Clean {
		t.Fatalf("IntegrateWorktreesInRoots(integrationWT=\"\") failed: rep=%+v err=%v", autoRep, err)
	}

	// 2. Advance repoRoot HEAD past baseSHA and create a conflict between wt1 and wt3.
	// Verify conflict report aborts the half-merged state so MERGE_HEAD and unmerged index entries are absent.
	writeTestRepoFile(t, repo, "README.md", "# Demo advanced on main\n")
	runCrewTestGit(t, repo, "add", "README.md")
	runCrewTestGit(t, repo, "commit", "-m", "advance main HEAD past baseSHA")

	wt3, _, err := CreateNamedTaskWorktreeInRoots(ctx, repo, "gemini", "inc3", baseSHA, roots)
	if err != nil {
		t.Fatalf("create wt3: %v", err)
	}
	writeTestRepoFile(t, wt3.Path, "pkg/shared.go", "package pkg\n\nfunc Alpha() int {\n\treturn 777\n}\n\nfunc Beta() int {\n\treturn 2\n}\n")

	conflictRep, err := IntegrateWorktreesInRoots(ctx, repo, wtInt.Path, []string{wt1.Path, wt3.Path}, roots)
	if err != nil {
		t.Fatalf("IntegrateWorktreesInRoots conflict error: %v", err)
	}
	if conflictRep.Clean || len(conflictRep.ConflictFiles) == 0 || conflictRep.ConflictFiles[0] != "pkg/shared.go" {
		t.Fatalf("expected conflict on pkg/shared.go, got %+v", conflictRep)
	}
	if len(conflictRep.AppliedBranches) != 1 || conflictRep.AppliedBranches[0] != wt1.Branch || conflictRep.ChangedFiles < 1 {
		t.Fatalf("expected wt1 stats recorded before merge --abort, got %+v", conflictRep)
	}

	// Verify MERGE_HEAD and unmerged index entries were cleaned up by `git merge --abort`!
	if _, _, code, _ := runGitCommand(ctx, wtInt.Path, "rev-parse", "-q", "--verify", "MERGE_HEAD"); code == 0 {
		t.Fatal("expected MERGE_HEAD to be absent in cleanIntegration after conflict abort")
	}
	if lingering := listUnmergedConflictFiles(ctx, wtInt.Path); len(lingering) > 0 {
		t.Fatalf("expected zero lingering unmerged index entries after conflict abort, got %v", lingering)
	}
}
