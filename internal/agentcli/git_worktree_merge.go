package agentcli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

// WorktreeMergeReport summarizes a 3-way worktree merge preview or multi-worker
// integration pass.
type WorktreeMergeReport struct {
	Clean           bool     `json:"clean"`
	ConflictFiles   []string `json:"conflict_files,omitempty"`
	ChangedFiles    int      `json:"changed_files,omitempty"`
	Additions       int      `json:"additions,omitempty"`
	Deletions       int      `json:"deletions,omitempty"`
	AppliedBranches []string `json:"applied_branches,omitempty"`
	Summary         string   `json:"summary,omitempty"`
}

// PreviewWorktreeMerge performs a zero-side-effect 3-way merge check of
// sourceWT onto targetWT.
func PreviewWorktreeMerge(ctx context.Context, repoCwd, targetWT, sourceWT string) (WorktreeMergeReport, error) {
	return PreviewWorktreeMergeInRoots(ctx, repoCwd, targetWT, sourceWT, nil)
}

// PreviewWorktreeMergeInRoots performs a zero-side-effect 3-way conflict check
// via `git merge-tree --write-tree` (with automatic fallback for older Git)
// while enforcing allowedRoots.
func PreviewWorktreeMergeInRoots(ctx context.Context, repoCwd, targetWT, sourceWT string, allowedRoots []string) (WorktreeMergeReport, error) {
	repoRoot, _, err := resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil {
		return WorktreeMergeReport{}, err
	}
	_, cleanSource, sourceBranch, err := validateManagedWorktreePath(ctx, repoCwd, sourceWT, allowedRoots)
	if err != nil {
		return WorktreeMergeReport{}, err
	}
	cleanTarget := repoRoot
	if trimmedTarget := strings.TrimSpace(targetWT); trimmedTarget != "" && !isSameResolvedDir(trimmedTarget, repoRoot) {
		_, cleanTarget, _, err = validateManagedWorktreePath(ctx, repoCwd, trimmedTarget, allowedRoots)
		if err != nil {
			return WorktreeMergeReport{}, err
		}
	}

	targetSHA, _, err := SnapshotWorktreeCommit(ctx, cleanTarget)
	if err != nil {
		return WorktreeMergeReport{}, err
	}
	sourceSHA, srcChanged, err := SnapshotWorktreeCommit(ctx, cleanSource)
	if err != nil {
		return WorktreeMergeReport{}, err
	}
	if !srcChanged || targetSHA == sourceSHA {
		return WorktreeMergeReport{Clean: true, Summary: "No changes to merge."}, nil
	}
	if _, _, code, aErr := runGitCommand(ctx, repoRoot, "merge-base", "--is-ancestor", sourceSHA, targetSHA); aErr == nil && code == 0 {
		return WorktreeMergeReport{Clean: true, Summary: "Already up to date."}, nil
	}
	applied := nonEmptySlice(sourceBranch)
	if _, _, code, aErr := runGitCommand(ctx, repoRoot, "merge-base", "--is-ancestor", targetSHA, sourceSHA); aErr == nil && code == 0 {
		files, add, del := diffNumstatBetweenRefs(ctx, repoRoot, targetSHA, sourceSHA)
		return WorktreeMergeReport{
			Clean:           true,
			ChangedFiles:    files,
			Additions:       add,
			Deletions:       del,
			AppliedBranches: applied,
			Summary:         fmt.Sprintf("Clean fast-forward merge (%d changed files).", files),
		}, nil
	}
	return previewMergeCommits(ctx, repoRoot, targetSHA, sourceSHA, applied)
}

func previewMergeCommits(ctx context.Context, repoRoot, targetSHA, sourceSHA string, applied []string) (WorktreeMergeReport, error) {
	out, stderr, code, err := runGitCommand(ctx, repoRoot, "merge-tree", "--write-tree", "--name-only", "--no-messages", targetSHA, sourceSHA)
	if code == 129 || strings.Contains(stderr, "unknown option") || strings.Contains(stderr, "usage:") {
		out, stderr, code, err = runGitCommand(ctx, repoRoot, "merge-tree", "--write-tree", "--name-only", targetSHA, sourceSHA)
	}
	if code == 129 || strings.Contains(stderr, "unknown option") || strings.Contains(stderr, "usage:") {
		return previewMergeClassicFallback(ctx, repoRoot, targetSHA, sourceSHA, applied)
	}
	if err != nil && code != 1 {
		return WorktreeMergeReport{}, fmt.Errorf("git merge-tree failed: %s", strings.TrimSpace(stderr))
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(out), "\r\n", "\n"), "\n")
	if code == 0 && len(lines) > 0 && lines[0] != "" {
		mergedTree := strings.TrimSpace(lines[0])
		files, add, del := diffNumstatBetweenRefs(ctx, repoRoot, targetSHA, mergedTree)
		return WorktreeMergeReport{
			Clean:           true,
			ChangedFiles:    files,
			Additions:       add,
			Deletions:       del,
			AppliedBranches: applied,
			Summary:         fmt.Sprintf("Clean 3-way merge (%d changed files).", files),
		}, nil
	}
	if code == 1 {
		var conflicts []string
		seen := make(map[string]struct{})
		for _, raw := range lines[1:] {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				break
			}
			p := filepath.ToSlash(unquoteGitPorcelainToken(trimmed))
			if p == "" || isHiddenDeskPeerGitRelPath(p) {
				continue
			}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				conflicts = append(conflicts, p)
			}
		}
		sort.Strings(conflicts)
		return WorktreeMergeReport{
			Clean:         false,
			ConflictFiles: conflicts,
			Summary:       fmt.Sprintf("Merge conflict in %d file(s).", len(conflicts)),
		}, nil
	}
	return WorktreeMergeReport{}, fmt.Errorf("git merge-tree failed (exit %d): %s", code, strings.TrimSpace(stderr))
}

// previewMergeClassicFallback handles Git < 2.38 where `merge-tree --write-tree`
// is unavailable, using 3-argument `git merge-tree <base> <b1> <b2>` in memory.
func previewMergeClassicFallback(ctx context.Context, repoRoot, targetSHA, sourceSHA string, applied []string) (WorktreeMergeReport, error) {
	mbOut, stderr, code, err := runGitCommand(ctx, repoRoot, "merge-base", targetSHA, sourceSHA)
	if err != nil || code != 0 || strings.TrimSpace(mbOut) == "" {
		return WorktreeMergeReport{}, fmt.Errorf("git merge-base failed: %s", strings.TrimSpace(stderr))
	}
	mergeBase := strings.TrimSpace(mbOut)
	mtOut, mtErr, mtCode, gErr := runGitCommand(ctx, repoRoot, "merge-tree", mergeBase, targetSHA, sourceSHA)
	if gErr != nil || mtCode != 0 {
		return WorktreeMergeReport{}, fmt.Errorf("classic git merge-tree failed: %s", strings.TrimSpace(mtErr))
	}
	if conflicts := parseClassicMergeTreeConflicts(mtOut); len(conflicts) > 0 {
		return WorktreeMergeReport{
			Clean:         false,
			ConflictFiles: conflicts,
			Summary:       fmt.Sprintf("Merge conflict in %d file(s).", len(conflicts)),
		}, nil
	}
	files, add, del := diffNumstatBetweenRefs(ctx, repoRoot, mergeBase, sourceSHA)
	return WorktreeMergeReport{
		Clean:           true,
		ChangedFiles:    files,
		Additions:       add,
		Deletions:       del,
		AppliedBranches: applied,
		Summary:         fmt.Sprintf("Clean 3-way merge (%d changed files).", files),
	}, nil
}

func parseClassicMergeTreeConflicts(out string) []string {
	seen := make(map[string]struct{})
	var curFiles []string
	curConflict := false
	flush := func() {
		if curConflict {
			for _, f := range curFiles {
				if f != "" && !isHiddenDeskPeerGitRelPath(f) {
					seen[f] = struct{}{}
				}
			}
		}
		curFiles = nil
		curConflict = false
	}
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") &&
			!strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "-") &&
			!strings.HasPrefix(raw, "@@") && !strings.HasPrefix(raw, "<") &&
			!strings.HasPrefix(raw, "=") && !strings.HasPrefix(raw, ">") &&
			strings.TrimSpace(raw) != "" {
			flush()
			lower := strings.ToLower(strings.TrimSpace(raw))
			if strings.Contains(lower, "added in both") || strings.Contains(lower, "removed in ") {
				curConflict = true
			}
			continue
		}
		if strings.HasPrefix(raw, "+<<<<<<<") || strings.HasPrefix(raw, "<<<<<<<") {
			curConflict = true
			continue
		}
		trimmed := strings.TrimSpace(raw)
		for _, tag := range []string{"base", "our", "their"} {
			if strings.HasPrefix(trimmed, tag+" ") {
				fields := strings.Fields(trimmed)
				if len(fields) >= 4 {
					if idx := strings.Index(trimmed, fields[2]); idx >= 0 {
						p := filepath.ToSlash(strings.TrimSpace(trimmed[idx+len(fields[2]):]))
						curFiles = append(curFiles, unquoteGitPorcelainToken(p))
					}
				}
			}
		}
	}
	flush()
	if len(seen) == 0 {
		return nil
	}
	res := make([]string, 0, len(seen))
	for f := range seen {
		res = append(res, f)
	}
	sort.Strings(res)
	return res
}

// IntegrateWorktrees resets or creates integrationWT at baseRef and merges each
// worker worktree cleanly in order, stopping and reporting ConflictFiles if any
// conflict occurs.
func IntegrateWorktrees(ctx context.Context, repoCwd, integrationWT string, workerWTs []string) (WorktreeMergeReport, error) {
	return IntegrateWorktreesInRoots(ctx, repoCwd, integrationWT, workerWTs, nil)
}

// IntegrateWorktreesInRoots resets or creates integrationWT at baseRef and
// merges each worker worktree cleanly in order while enforcing allowedRoots.
func IntegrateWorktreesInRoots(ctx context.Context, repoCwd, integrationWT string, workerWTs []string, allowedRoots []string) (WorktreeMergeReport, error) {
	repoRoot, _, err := resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil {
		return WorktreeMergeReport{}, err
	}

	type validatedWorker struct {
		path   string
		branch string
	}
	seenWT := make(map[string]struct{}, len(workerWTs))
	workers := make([]validatedWorker, 0, len(workerWTs))
	for _, rawWT := range workerWTs {
		if strings.TrimSpace(rawWT) == "" {
			continue
		}
		_, cleanWT, branch, vErr := validateManagedWorktreePath(ctx, repoCwd, rawWT, allowedRoots)
		if vErr != nil {
			return WorktreeMergeReport{}, vErr
		}
		key := pathDedupKey(cleanWT)
		if _, dup := seenWT[key]; dup {
			continue
		}
		seenWT[key] = struct{}{}
		if branch == "" {
			branch = filepath.Base(cleanWT)
		}
		workers = append(workers, validatedWorker{path: cleanWT, branch: branch})
	}

	baseSHA := ""
	if strings.TrimSpace(integrationWT) != "" {
		if _, existingInt, _, eErr := validateManagedWorktreePath(ctx, repoCwd, integrationWT, allowedRoots); eErr == nil {
			baseSHA = readWorktreeBaseMarker(ctx, existingInt)
		}
	}
	if baseSHA == "" && len(workers) > 0 {
		baseSHA = readWorktreeBaseMarker(ctx, workers[0].path)
		if baseSHA == "" {
			ref := resolveWorktreeBaseRef(ctx, repoRoot, workers[0].path)
			baseSHA, _ = resolveValidatedBaseCommit(ctx, repoRoot, ref)
		}
	}
	if baseSHA == "" {
		if baseSHA, err = resolveValidatedBaseCommit(ctx, repoRoot, "HEAD"); err != nil {
			return WorktreeMergeReport{}, err
		}
	}

	cleanIntegration, err := prepareOrResetIntegrationWorktree(ctx, repoCwd, repoRoot, integrationWT, baseSHA, allowedRoots)
	if err != nil {
		return WorktreeMergeReport{}, err
	}
	if isSameResolvedDir(cleanIntegration, repoRoot) {
		return WorktreeMergeReport{}, errors.New("integration worktree must not point to main repository root")
	}

	var applied []string
	for _, w := range workers {
		if isSameResolvedDir(w.path, cleanIntegration) {
			continue
		}
		snapSHA, hasChanges, sErr := SnapshotWorktreeCommit(ctx, w.path)
		if sErr != nil {
			return WorktreeMergeReport{}, sErr
		}
		if !hasChanges {
			continue
		}
		_, stderr, code, mErr := runGitCommand(
			ctx,
			cleanIntegration,
			"-c", "user.name=DeskPeer Crew",
			"-c", "user.email=crew@deskpeer.local",
			"merge", "--no-edit", "-m", "Integrate "+w.branch, snapSHA,
		)
		if mErr == nil && code == 0 {
			applied = append(applied, w.branch)
			continue
		}

		conflicts := listUnmergedConflictFiles(ctx, cleanIntegration)
		if len(conflicts) == 0 {
			intHeadOut, _, hCode, hErr := runGitCommand(ctx, cleanIntegration, "rev-parse", "--verify", "HEAD")
			intHeadSHA := strings.TrimSpace(intHeadOut)
			if hErr == nil && hCode == 0 && intHeadSHA != "" {
				if preview, pErr := previewMergeCommits(ctx, repoRoot, intHeadSHA, snapSHA, nil); pErr == nil && !preview.Clean {
					conflicts = preview.ConflictFiles
				}
			}
		}
		if len(conflicts) == 0 {
			_, _, _, _ = runGitCommand(ctx, cleanIntegration, "merge", "--abort")
			msg := strings.TrimSpace(stderr)
			if msg == "" && mErr != nil {
				msg = mErr.Error()
			}
			return WorktreeMergeReport{}, fmt.Errorf("git merge %s failed: %s", w.branch, msg)
		}
		files, add, del := diffNumstatBetweenRefs(ctx, cleanIntegration, baseSHA, "HEAD")
		_, _, _, _ = runGitCommand(ctx, cleanIntegration, "merge", "--abort")
		return WorktreeMergeReport{
			Clean:           false,
			ConflictFiles:   conflicts,
			ChangedFiles:    files,
			Additions:       add,
			Deletions:       del,
			AppliedBranches: applied,
			Summary:         fmt.Sprintf("Merge conflict integrating %s (%d conflicting file(s)).", w.branch, len(conflicts)),
		}, nil
	}

	_ = BootstrapWorktreeIncludeSkipExisting(repoRoot, cleanIntegration)
	files, add, del := diffNumstatBetweenRefs(ctx, cleanIntegration, baseSHA, "HEAD")
	return WorktreeMergeReport{
		Clean:           true,
		ChangedFiles:    files,
		Additions:       add,
		Deletions:       del,
		AppliedBranches: applied,
		Summary:         fmt.Sprintf("Integrated %d branch(es) cleanly (%d changed files).", len(applied), files),
	}, nil
}

func prepareOrResetIntegrationWorktree(ctx context.Context, repoCwd, repoRoot, integrationWT, baseSHA string, allowedRoots []string) (string, error) {
	if strings.TrimSpace(integrationWT) == "" {
		info, _, err := createNamedTaskWorktreeInRoots(ctx, repoCwd, "crew", "integration", baseSHA, allowedRoots, false)
		if err != nil {
			return "", err
		}
		return info.Path, nil
	}
	if _, existingWT, _, err := validateManagedWorktreePath(ctx, repoCwd, integrationWT, allowedRoots); err == nil {
		_, _, _, _ = runGitCommand(ctx, existingWT, "merge", "--abort")
		if _, stderr, code, rErr := runGitCommand(ctx, existingWT, "reset", "--hard", baseSHA); rErr != nil || code != 0 {
			return "", fmt.Errorf("reset integration worktree failed: %s", strings.TrimSpace(stderr))
		}
		_, _, _, _ = runGitCommand(ctx, existingWT, "clean", "-fdx", "-e", AttachmentsDirName, "-e", WorktreesDirName)
		writeWorktreeBaseMarker(ctx, existingWT, baseSHA)
		return existingWT, nil
	}

	wtRoot := filepath.Clean(filepath.Join(repoRoot, WorktreesDirName))
	if err := ensureSafeWorktreesDir(repoRoot, wtRoot); err != nil {
		return "", err
	}
	cand := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(integrationWT)))
	rel, rErr := filepath.Rel(wtRoot, cand)
	if rErr != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) || strings.ContainsAny(rel, `/\`) {
		return "", errors.New("integration worktree path must reside directly under .deskpeer-worktrees")
	}
	branch := worktreeBranchPrefix + sanitizeWorktreeSegment(rel) + "-" + protocol.NewID()[:6]
	ensureWorktreesExcluded(ctx, repoRoot)
	if _, stderr, code, gErr := runGitCommand(ctx, repoRoot, "worktree", "add", "-b", branch, cand, baseSHA); gErr != nil || code != 0 {
		return "", fmt.Errorf("create integration worktree failed: %s", strings.TrimSpace(stderr))
	}
	writeWorktreeBaseMarker(ctx, cand, baseSHA)
	_, cleanWT, _, err := validateManagedWorktreePath(ctx, repoCwd, cand, allowedRoots)
	return cleanWT, err
}

func listUnmergedConflictFiles(ctx context.Context, cleanWT string) []string {
	out, _, code, err := runGitCommand(ctx, cleanWT, "diff", "--name-only", "--diff-filter=U")
	if err != nil || code != 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var res []string
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		p := filepath.ToSlash(unquoteGitPorcelainToken(strings.TrimSpace(raw)))
		if p == "" || isHiddenDeskPeerGitRelPath(p) {
			continue
		}
		if _, dup := seen[p]; !dup {
			seen[p] = struct{}{}
			res = append(res, p)
		}
	}
	sort.Strings(res)
	return res
}

func diffNumstatBetweenRefs(ctx context.Context, cwd, fromRef, toRef string) (files, additions, deletions int) {
	out, _, code, err := runGitCommand(ctx, cwd, "diff", "--numstat", fromRef, toRef)
	if err != nil || code != 0 {
		return 0, 0, 0
	}
	seen := make(map[string]struct{})
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		parts := strings.SplitN(strings.TrimSpace(raw), "\t", 3)
		if len(parts) < 3 {
			continue
		}
		p := filepath.ToSlash(strings.TrimSpace(parts[2]))
		if p == "" || isHiddenDeskPeerGitRelPath(p) {
			continue
		}
		seen[p] = struct{}{}
		if a, aErr := strconv.Atoi(parts[0]); aErr == nil {
			additions += a
		}
		if d, dErr := strconv.Atoi(parts[1]); dErr == nil {
			deletions += d
		}
	}
	return len(seen), additions, deletions
}

func nonEmptySlice(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{strings.TrimSpace(s)}
}
