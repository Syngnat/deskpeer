package agentcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	// WorktreesDirName holds isolated DeskPeer-managed Git worktrees inside a
	// repository root and is automatically added to .git/info/exclude so it
	// never pollutes git status.
	WorktreesDirName       = ".deskpeer-worktrees"
	worktreeBranchPrefix   = "deskpeer-wt/"
	maxGitInfoExcludeBytes = 256 * 1024
)

func ensureWorktreesExcluded(ctx context.Context, repoCwd string) {
	ensureDeskPeerDirsExcluded(ctx, repoCwd)
}

func ensureDeskPeerDirsExcluded(ctx context.Context, repoCwd string) {
	gitDirOut, _, code, err := runGitCommand(ctx, repoCwd, "rev-parse", "--git-common-dir")
	if err != nil || code != 0 {
		return
	}
	gitDir := strings.TrimSpace(gitDirOut)
	if gitDir == "" {
		return
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repoCwd, filepath.FromSlash(gitDir))
	}
	gitDir = stripWindowsVerbatimPrefix(filepath.Clean(gitDir))
	if isWindowsUNCPath(gitDir) {
		return
	}
	infoDir := filepath.Join(gitDir, "info")
	excludePath := filepath.Join(infoDir, "exclude")

	_ = WithActiveConsoleUserFS(func() error {
		if winlock.RejectReparsePointPath(gitDir) != nil {
			return nil
		}
		gInfo, gErr := os.Lstat(gitDir)
		if gErr != nil || !gInfo.IsDir() || gInfo.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if winlock.RejectReparsePointPath(infoDir) != nil {
			return nil
		}
		if iInfo, iErr := os.Lstat(infoDir); iErr == nil {
			if !iInfo.IsDir() || iInfo.Mode()&os.ModeSymlink != 0 {
				return nil
			}
		} else if os.IsNotExist(iErr) {
			if mErr := os.MkdirAll(infoDir, 0o755); mErr != nil {
				return nil
			}
		} else {
			return nil
		}
		if winlock.RejectReparsePointPath(excludePath) != nil {
			return nil
		}
		var text string
		if exInfo, exErr := os.Lstat(excludePath); exErr == nil {
			if !exInfo.Mode().IsRegular() || exInfo.Size() > maxGitInfoExcludeBytes {
				return nil
			}
			existing, rErr := readSafeRegularFileBounded(excludePath, maxGitInfoExcludeBytes)
			if rErr != nil {
				return nil
			}
			text = string(existing)
		} else if !os.IsNotExist(exErr) {
			return nil
		}

		changed := false
		for _, pattern := range []string{WorktreesDirName + "/", AttachmentsDirName + "/"} {
			if !gitExcludeContainsPattern(text, pattern) {
				if text != "" && !strings.HasSuffix(text, "\n") {
					text += "\n"
				}
				text += pattern + "\n"
				changed = true
			}
		}
		if !changed {
			return nil
		}
		tmp, cErr := os.CreateTemp(infoDir, ".deskpeer-exclude-*")
		if cErr != nil {
			return cErr
		}
		tmpName := tmp.Name()
		if _, wErr := tmp.WriteString(text); wErr != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return wErr
		}
		if closeErr := tmp.Close(); closeErr != nil {
			_ = os.Remove(tmpName)
			return closeErr
		}
		if winlock.RejectReparsePointPath(excludePath) != nil {
			_ = os.Remove(tmpName)
			return nil
		}
		if exInfo, exErr := os.Lstat(excludePath); exErr == nil && !exInfo.Mode().IsRegular() {
			_ = os.Remove(tmpName)
			return nil
		}
		if rErr := renameWithRetry(tmpName, excludePath); rErr != nil {
			_ = os.Remove(tmpName)
			return rErr
		}
		return nil
	})
}

func gitExcludeContainsPattern(content, pattern string) bool {
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(rawLine) == pattern {
			return true
		}
	}
	return false
}

func ensureSafeWorktreesDir(repoRoot, wtRoot string) error {
	cleanRepo := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(repoRoot)))
	cleanWT := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(wtRoot)))
	if cleanRepo == "" || cleanWT == "" || isWindowsUNCPath(cleanRepo) || isWindowsUNCPath(cleanWT) {
		return ErrWorkspaceNotAllowed
	}
	return WithActiveConsoleUserFS(func() error {
		if rErr := winlock.RejectReparsePointPath(cleanRepo); rErr != nil {
			return rErr
		}
		if rErr := winlock.RejectReparsePointPath(cleanWT); rErr != nil {
			return rErr
		}
		if info, lErr := os.Lstat(cleanWT); lErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("refusing to use symlinked .deskpeer-worktrees directory")
			}
			if !info.IsDir() {
				return errors.New(".deskpeer-worktrees exists and is not a directory")
			}
		} else if !os.IsNotExist(lErr) {
			return lErr
		}
		if mErr := os.MkdirAll(cleanWT, 0o755); mErr != nil {
			return mErr
		}
		if rErr := winlock.RejectReparsePointPath(cleanWT); rErr != nil {
			return rErr
		}
		info, lErr := os.Lstat(cleanWT)
		if lErr != nil {
			return lErr
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe .deskpeer-worktrees directory")
		}
		realRepo, rErr := filepath.EvalSymlinks(cleanRepo)
		if rErr != nil {
			return rErr
		}
		realWT, wErr := filepath.EvalSymlinks(cleanWT)
		if wErr != nil {
			return wErr
		}
		if !isPathWithinRoot(realRepo, realWT) {
			return errors.New(".deskpeer-worktrees escapes repository root")
		}
		return nil
	})
}

func sanitizeWorktreeSegment(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "agent"
	}
	out := b.String()
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func resolveAuthorizedWorktreeRepoRoot(ctx context.Context, repoCwd string, allowedRoots []string) (repoRoot string, relSubdir string, err error) {
	if !isGitRepo(ctx, repoCwd) {
		return "", "", ErrNotGitRepo
	}
	topOut, _, code, err := runGitCommand(ctx, repoCwd, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		return "", "", ErrNotGitRepo
	}
	rawTop := filepath.Clean(strings.TrimSpace(topOut))
	if len(allowedRoots) > 0 {
		validatedRoot, vErr := ValidateWorkspaceDir(rawTop, allowedRoots)
		if vErr != nil {
			return "", "", vErr
		}
		repoRoot = validatedRoot
	} else {
		repoRoot = rawTop
	}
	cleanCwd := filepath.Clean(strings.TrimSpace(repoCwd))
	if len(allowedRoots) > 0 {
		if vc, cErr := ValidateWorkspaceDir(cleanCwd, allowedRoots); cErr == nil {
			cleanCwd = vc
		}
	}
	if rel, rErr := filepath.Rel(repoRoot, cleanCwd); rErr == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
		relSubdir = rel
	}
	return repoRoot, relSubdir, nil
}

// ResolveWorktreeSubdir returns the path inside wtPath corresponding to
// repoCwd's relative subdirectory within the Git repository root (or wtPath
// itself if repoCwd is at the repo root or the subdirectory does not exist in
// wtPath).
func ResolveWorktreeSubdir(ctx context.Context, repoCwd, wtPath string, allowedRoots []string) string {
	cleanWT := filepath.Clean(strings.TrimSpace(wtPath))
	if cleanWT == "" {
		return ""
	}
	_, relSubdir, err := resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil || relSubdir == "" {
		return cleanWT
	}
	candidate := filepath.Join(cleanWT, relSubdir)
	var isDir bool
	_ = WithActiveConsoleUserFS(func() error {
		st, sErr := os.Stat(candidate)
		isDir = sErr == nil && st.IsDir()
		return nil
	})
	if isDir {
		return candidate
	}
	return cleanWT
}

func resolveWorktreeBaseRef(ctx context.Context, repoRoot, cleanWT string) string {
	if recorded := readWorktreeBaseMarker(ctx, cleanWT); recorded != "" {
		return recorded
	}
	mainHead, _, code, err := runGitCommand(ctx, repoRoot, "rev-parse", "HEAD")
	if err == nil && code == 0 && strings.TrimSpace(mainHead) != "" {
		mbOut, _, mbCode, mbErr := runGitCommand(ctx, cleanWT, "merge-base", "HEAD", strings.TrimSpace(mainHead))
		if mbErr == nil && mbCode == 0 && strings.TrimSpace(mbOut) != "" {
			return strings.TrimSpace(mbOut)
		}
	}
	return "HEAD"
}

func computeWorktreeDiffStats(ctx context.Context, repoRoot, cleanWT string) (files, additions, deletions int) {
	baseRef := resolveWorktreeBaseRef(ctx, repoRoot, cleanWT)
	seen := make(map[string]struct{})
	if numOut, _, code, err := runGitCommand(ctx, cleanWT, "diff", "--numstat", baseRef); err == nil && code == 0 {
		for _, line := range strings.Split(strings.ReplaceAll(numOut, "\r\n", "\n"), "\n") {
			parts := strings.SplitN(strings.TrimSpace(line), "\t", 3)
			if len(parts) < 3 {
				continue
			}
			p := filepath.ToSlash(strings.TrimSpace(parts[2]))
			if p == "" || strings.HasPrefix(p, AttachmentsDirName+"/") || p == AttachmentsDirName {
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
	}
	if untrackedOut, _, code, err := runGitCommand(ctx, cleanWT, "ls-files", "--others", "--exclude-standard"); err == nil && code == 0 {
		for _, line := range strings.Split(strings.ReplaceAll(untrackedOut, "\r\n", "\n"), "\n") {
			p := filepath.ToSlash(strings.TrimSpace(line))
			if p == "" || strings.HasPrefix(p, AttachmentsDirName+"/") || p == AttachmentsDirName {
				continue
			}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				var raw []byte
				_ = WithActiveConsoleUserFS(func() error {
					safePath, info, safeOK := verifySafeWorkspaceRegularFile(cleanWT, p)
					if !safeOK || info.Size() <= 0 || info.Size() > 512*1024 {
						return nil
					}
					data, rErr := readSafeRegularFileBounded(safePath, 512*1024)
					if rErr == nil {
						raw = data
					}
					return nil
				})
				if len(raw) > 0 && len(raw) <= 512*1024 {
					additions += strings.Count(string(raw), "\n")
					if raw[len(raw)-1] != '\n' {
						additions++
					}
				}
			}
		}
	}
	return len(seen), additions, deletions
}

// CreateTaskWorktree creates an isolated Git worktree at
// <repoRoot>/.deskpeer-worktrees/<id> on branch deskpeer-wt/<id> starting from
// HEAD so an AI Agent (or parallel Arena contestants) can edit safely without
// touching the user's main working tree.
func CreateTaskWorktree(ctx context.Context, repoCwd, agentID string) (protocol.AgentWorktreeInfo, error) {
	info, _, err := CreateTaskWorktreeInRoots(ctx, repoCwd, agentID, nil)
	return info, err
}

// CreateTaskWorktreeInRoots enforces that the resolved Git repository root
// itself lies within allowedRoots (preventing subdirectory-to-repo-root sandbox
// escalation) and returns both the worktree metadata and the corresponding
// subdirectory working path inside the new worktree.
func CreateTaskWorktreeInRoots(ctx context.Context, repoCwd, agentID string, allowedRoots []string) (protocol.AgentWorktreeInfo, string, error) {
	return CreateNamedTaskWorktreeInRoots(ctx, repoCwd, agentID, "", "", allowedRoots)
}

// CreateNamedTaskWorktree creates an isolated Git worktree with an optional
// human-readable nameSlug and baseRef (defaulting to HEAD when empty).
func CreateNamedTaskWorktree(ctx context.Context, repoCwd, agentID, nameSlug, baseRef string) (protocol.AgentWorktreeInfo, error) {
	info, _, err := CreateNamedTaskWorktreeInRoots(ctx, repoCwd, agentID, nameSlug, baseRef, nil)
	return info, err
}

// CreateNamedTaskWorktreeInRoots creates an isolated Git worktree at
// <repoRoot>/.deskpeer-worktrees/<id> on branch deskpeer-wt/<id> starting from
// baseRef (or HEAD when empty), enforcing allowedRoots on the resolved Git
// repository root and bootstrapping optional .worktreeinclude regular files.
func CreateNamedTaskWorktreeInRoots(ctx context.Context, repoCwd, agentID, nameSlug, baseRef string, allowedRoots []string) (protocol.AgentWorktreeInfo, string, error) {
	return createNamedTaskWorktreeInRoots(ctx, repoCwd, agentID, nameSlug, baseRef, allowedRoots, true)
}

func createNamedTaskWorktreeInRoots(ctx context.Context, repoCwd, agentID, nameSlug, baseRef string, allowedRoots []string, bootstrapInclude bool) (protocol.AgentWorktreeInfo, string, error) {
	repoRoot, relSubdir, err := resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil {
		return protocol.AgentWorktreeInfo{}, "", err
	}
	resolvedBaseSHA, err := resolveValidatedBaseCommit(ctx, repoRoot, baseRef)
	if err != nil {
		return protocol.AgentWorktreeInfo{}, "", err
	}
	ensureWorktreesExcluded(ctx, repoRoot)

	wtID := buildManagedWorktreeID(agentID, nameSlug)
	branch := worktreeBranchPrefix + wtID
	wtRoot := filepath.Join(repoRoot, WorktreesDirName)
	wtPath := filepath.Join(wtRoot, wtID)

	if err := ensureSafeWorktreesDir(repoRoot, wtRoot); err != nil {
		return protocol.AgentWorktreeInfo{}, "", fmt.Errorf("create worktree root: %w", err)
	}

	_, stderr, code, err := runGitCommand(ctx, repoRoot, "worktree", "add", "-b", branch, wtPath, resolvedBaseSHA)
	if err != nil || code != 0 {
		errText := strings.TrimSpace(stderr)
		if errText == "" && err != nil {
			errText = err.Error()
		}
		return protocol.AgentWorktreeInfo{}, "", fmt.Errorf("git worktree add failed: %s", errText)
	}
	writeWorktreeBaseMarker(ctx, wtPath, resolvedBaseSHA)
	if bootstrapInclude {
		_ = BootstrapWorktreeInclude(repoRoot, wtPath)
	}

	runCwd := wtPath
	if relSubdir != "" {
		candidate := filepath.Join(wtPath, relSubdir)
		var isDir bool
		_ = WithActiveConsoleUserFS(func() error {
			st, sErr := os.Stat(candidate)
			isDir = sErr == nil && st.IsDir()
			return nil
		})
		if isDir {
			runCwd = candidate
		}
	}
	return protocol.AgentWorktreeInfo{
		ID:        wtID,
		Path:      wtPath,
		Branch:    branch,
		AgentID:   strings.TrimSpace(agentID),
		CreatedAt: time.Now().UTC().Unix(),
	}, runCwd, nil
}

func buildManagedWorktreeID(agentID, nameSlug string) string {
	shortID := protocol.NewID()[:8]
	trimmedSlug := strings.TrimSpace(nameSlug)
	if trimmedSlug == "" {
		return fmt.Sprintf("%s-%s", sanitizeWorktreeSegment(agentID), shortID)
	}
	slugSeg := sanitizeWorktreeSegment(trimmedSlug)
	if strings.TrimSpace(agentID) == "" {
		return fmt.Sprintf("%s-%s", slugSeg, shortID)
	}
	return fmt.Sprintf("%s-%s-%s", sanitizeWorktreeSegment(agentID), slugSeg, shortID)
}

// ListTaskWorktrees lists active DeskPeer-managed worktrees under repoCwd with
// live diff stats.
func ListTaskWorktrees(ctx context.Context, repoCwd string) ([]protocol.AgentWorktreeInfo, error) {
	return ListTaskWorktreesInRoots(ctx, repoCwd, nil)
}

// ListTaskWorktreesInRoots lists active DeskPeer-managed worktrees while
// enforcing that the repository root lies within allowedRoots.
func ListTaskWorktreesInRoots(ctx context.Context, repoCwd string, allowedRoots []string) ([]protocol.AgentWorktreeInfo, error) {
	repoRoot, _, err := resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil {
		return nil, err
	}
	wtPrefix := filepath.Clean(filepath.Join(repoRoot, WorktreesDirName))

	out, _, code, err := runGitCommand(ctx, repoRoot, "worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("git worktree list failed")
	}

	var result []protocol.AgentWorktreeInfo
	var curPath, curBranch string
	flush := func() {
		if curPath == "" {
			return
		}
		clean := filepath.Clean(curPath)
		rel, rErr := filepath.Rel(wtPrefix, clean)
		if rErr == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			id := filepath.Base(clean)
			agentID := id
			if dash := strings.LastIndexByte(id, '-'); dash > 0 {
				agentID = id[:dash]
			}
			files, add, del := computeWorktreeDiffStats(ctx, repoRoot, clean)
			info := protocol.AgentWorktreeInfo{
				ID:           id,
				Path:         clean,
				Branch:       strings.TrimPrefix(curBranch, "refs/heads/"),
				AgentID:      agentID,
				ChangedFiles: files,
				Additions:    add,
				Deletions:    del,
			}
			result = append(result, info)
		}
		curPath, curBranch = "", ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			curPath = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		} else if strings.HasPrefix(line, "branch ") {
			curBranch = strings.TrimSpace(strings.TrimPrefix(line, "branch "))
		}
	}
	flush()
	return result, nil
}

func validateManagedWorktreePath(ctx context.Context, repoCwd, wtPath string, allowedRoots []string) (repoRoot string, cleanWT string, branch string, err error) {
	repoRoot, _, err = resolveAuthorizedWorktreeRepoRoot(ctx, repoCwd, allowedRoots)
	if err != nil {
		return "", "", "", err
	}
	wtPrefix := filepath.Clean(filepath.Join(repoRoot, WorktreesDirName))
	cleanWT = filepath.Clean(strings.TrimSpace(wtPath))
	rel, rErr := filepath.Rel(wtPrefix, cleanWT)
	if rErr != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", "", "", errors.New("worktree path is outside DeskPeer managed worktrees")
	}
	if err := WithActiveConsoleUserFS(func() error {
		if isWindowsUNCPath(wtPrefix) || isWindowsUNCPath(cleanWT) {
			return ErrWorkspaceNotAllowed
		}
		if rpErr := winlock.RejectReparsePointPath(wtPrefix); rpErr != nil {
			return rpErr
		}
		if pInfo, lErr := os.Lstat(wtPrefix); lErr != nil || !pInfo.IsDir() || pInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe DeskPeer managed worktrees root")
		}
		if rpErr := winlock.RejectReparsePointPath(cleanWT); rpErr != nil {
			return rpErr
		}
		if wInfo, lErr := os.Lstat(cleanWT); lErr != nil || !wInfo.IsDir() || wInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("worktree path is not a regular directory")
		}
		realPrefix, pErr := filepath.EvalSymlinks(wtPrefix)
		if pErr != nil {
			return pErr
		}
		realWT, wErr := filepath.EvalSymlinks(cleanWT)
		if wErr != nil {
			return wErr
		}
		realRel, relErr := filepath.Rel(filepath.Clean(realPrefix), filepath.Clean(realWT))
		if relErr != nil || realRel == "." || strings.HasPrefix(realRel, "..") || filepath.IsAbs(realRel) {
			return errors.New("worktree path resolves outside DeskPeer managed worktrees")
		}
		cleanWT = filepath.Clean(realWT)
		return nil
	}); err != nil {
		return "", "", "", err
	}
	branchOut, _, _, _ := runGitCommand(ctx, cleanWT, "rev-parse", "--abbrev-ref", "HEAD")
	return repoRoot, cleanWT, strings.TrimSpace(branchOut), nil
}

// ApplyTaskWorktree applies all committed, tracked, and untracked changes from
// a managed worktree onto the main repository working tree.
func ApplyTaskWorktree(ctx context.Context, repoCwd, wtPath string) (string, error) {
	return ApplyTaskWorktreeInRoots(ctx, repoCwd, wtPath, nil)
}

// ApplyTaskWorktreeInRoots applies all committed, tracked, and untracked
// changes from a managed worktree onto the main repository working tree while
// enforcing allowedRoots and active console user filesystem permissions.
func ApplyTaskWorktreeInRoots(ctx context.Context, repoCwd, wtPath string, allowedRoots []string) (string, error) {
	repoRoot, cleanWT, _, err := validateManagedWorktreePath(ctx, repoCwd, wtPath, allowedRoots)
	if err != nil {
		return "", err
	}
	// Stage untracked files inside the worktree temporarily using intent-to-add
	// so `git diff <baseRef>` captures new files alongside committed and unstaged
	// edits, then always reset those temporary intent-to-add index entries so
	// cleanWT's index is never polluted (and any pre-staged files stay untouched).
	var intentToAddFiles []string
	if untrackedOut, _, uCode, uErr := runGitCommand(ctx, cleanWT, "ls-files", "--others", "--exclude-standard", "--", "."); uErr == nil && uCode == 0 {
		for _, rawLine := range strings.Split(strings.ReplaceAll(untrackedOut, "\r\n", "\n"), "\n") {
			p := filepath.ToSlash(strings.TrimSpace(rawLine))
			if p != "" && !isHiddenDeskPeerGitRelPath(p) {
				intentToAddFiles = append(intentToAddFiles, p)
			}
		}
	}
	if len(intentToAddFiles) > 0 {
		addArgs := append([]string{"add", "-N", "--"}, intentToAddFiles...)
		_, _, _, _ = runGitCommand(ctx, cleanWT, addArgs...)
		defer func() {
			resetArgs := append([]string{"reset", "--"}, intentToAddFiles...)
			_, _, _, _ = runGitCommand(ctx, cleanWT, resetArgs...)
		}()
	}
	baseRef := resolveWorktreeBaseRef(ctx, repoRoot, cleanWT)
	patch, _, code, err := runGitCommand(ctx, cleanWT, "diff", "--binary", baseRef, "--", ".", ":!"+AttachmentsDirName, ":!"+WorktreesDirName)
	if err != nil || code != 0 {
		patch, _, code, err = runGitCommand(ctx, cleanWT, "diff", "--binary", baseRef, "--", ".")
		if err != nil || code != 0 {
			return "", errors.New("failed to compute worktree patch")
		}
	}
	if strings.TrimSpace(patch) == "" {
		return "No changes in worktree to apply.", nil
	}
	wtRoot := filepath.Join(repoRoot, WorktreesDirName)
	if err := ensureSafeWorktreesDir(repoRoot, wtRoot); err != nil {
		return "", err
	}
	var patchFile string
	if err := WithActiveConsoleUserFS(func() error {
		f, cErr := os.CreateTemp(wtRoot, ".deskpeer-wt-*.patch")
		if cErr != nil {
			return cErr
		}
		patchFile = f.Name()
		_, wErr := f.WriteString(patch)
		_ = f.Close()
		return wErr
	}); err != nil {
		return "", err
	}
	defer func() {
		_ = WithActiveConsoleUserFS(func() error {
			return os.Remove(patchFile)
		})
	}()

	_, stderr, applyCode, applyErr := runGitCommand(ctx, repoRoot, "apply", "--3way", patchFile)
	if applyErr != nil || applyCode != 0 {
		// Retry plain apply if --3way fails on untracked-only patches.
		_, stderr2, code2, err2 := runGitCommand(ctx, repoRoot, "apply", patchFile)
		if err2 != nil || code2 != 0 {
			msg := strings.TrimSpace(stderr2)
			if msg == "" {
				msg = strings.TrimSpace(stderr)
			}
			return "", fmt.Errorf("apply worktree patch failed: %s", msg)
		}
	}
	return "Applied worktree changes to main repository working tree.", nil
}

// RemoveTaskWorktree removes a managed worktree directory and deletes its
// temporary deskpeer-wt/* branch.
func RemoveTaskWorktree(ctx context.Context, repoCwd, wtPath string) error {
	return RemoveTaskWorktreeInRoots(ctx, repoCwd, wtPath, nil)
}

// RemoveTaskWorktreeInRoots removes a managed worktree directory and deletes
// its temporary deskpeer-wt/* branch while enforcing allowedRoots.
func RemoveTaskWorktreeInRoots(ctx context.Context, repoCwd, wtPath string, allowedRoots []string) error {
	repoRoot, cleanWT, branch, err := validateManagedWorktreePath(ctx, repoCwd, wtPath, allowedRoots)
	if err != nil {
		return err
	}
	_, stderr, code, gErr := runGitCommand(ctx, repoRoot, "worktree", "remove", "--force", cleanWT)
	if gErr != nil || code != 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" && gErr != nil {
			msg = gErr.Error()
		}
		return fmt.Errorf("git worktree remove failed: %s", msg)
	}
	if strings.HasPrefix(branch, worktreeBranchPrefix) {
		_, _, _, _ = runGitCommand(ctx, repoRoot, "branch", "-D", branch)
	}
	return nil
}
