package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

const worktreeBaseMarkerFile = "deskpeer-base"

func resolveValidatedBaseCommit(ctx context.Context, repoRoot, baseRef string) (string, error) {
	ref := strings.TrimSpace(baseRef)
	if ref == "" {
		ref = "HEAD"
	}
	if len(ref) > 256 || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return "", fmt.Errorf("invalid base git ref %q", baseRef)
	}
	for _, r := range ref {
		if r == 0 || unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("invalid character in base git ref %q", baseRef)
		}
	}
	out, stderr, code, err := runGitCommand(ctx, repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil || code != 0 || strings.TrimSpace(out) == "" {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = fmt.Sprintf("unknown git commit ref %q", ref)
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out), nil
}

func resolveWorktreeGitDir(ctx context.Context, cleanWT string) (string, error) {
	out, _, code, err := runGitCommand(ctx, cleanWT, "rev-parse", "--git-dir")
	if err != nil || code != 0 || strings.TrimSpace(out) == "" {
		return "", ErrNotGitRepo
	}
	gitDir := strings.TrimSpace(out)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(cleanWT, filepath.FromSlash(gitDir))
	}
	gitDir = stripWindowsVerbatimPrefix(filepath.Clean(gitDir))
	if isWindowsUNCPath(gitDir) {
		return "", ErrWorkspaceNotAllowed
	}
	if err := WithActiveConsoleUserFS(func() error {
		if rErr := winlock.RejectReparsePointPath(gitDir); rErr != nil {
			return rErr
		}
		st, lErr := os.Lstat(gitDir)
		if lErr != nil {
			return lErr
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe git metadata directory")
		}
		return nil
	}); err != nil {
		return "", err
	}
	return gitDir, nil
}

func writeWorktreeBaseMarker(ctx context.Context, wtPath, baseSHA string) {
	trimmed := strings.TrimSpace(baseSHA)
	if trimmed == "" {
		return
	}
	gitDir, err := resolveWorktreeGitDir(ctx, wtPath)
	if err != nil {
		return
	}
	markerPath := filepath.Join(gitDir, worktreeBaseMarkerFile)
	_ = WithActiveConsoleUserFS(func() error {
		if winlock.RejectReparsePointPath(markerPath) != nil {
			return nil
		}
		return os.WriteFile(markerPath, []byte(trimmed+"\n"), 0o600)
	})
}

func readWorktreeBaseMarker(ctx context.Context, wtPath string) string {
	gitDir, err := resolveWorktreeGitDir(ctx, wtPath)
	if err != nil {
		return ""
	}
	raw, err := readSafeRegularFileBounded(filepath.Join(gitDir, worktreeBaseMarkerFile), 256)
	if err != nil {
		return ""
	}
	cand := strings.TrimSpace(string(raw))
	if cand == "" {
		return ""
	}
	out, _, code, gErr := runGitCommand(ctx, wtPath, "rev-parse", "--verify", "--quiet", cand+"^{commit}")
	if gErr != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

func runGitCommandWithIndex(ctx context.Context, realCwd, indexFile string, args ...string) (string, string, int, error) {
	cleanCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	cleanIdx := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(indexFile)))
	if cleanCwd == "" || cleanIdx == "" || isWindowsUNCPath(cleanCwd) || isWindowsUNCPath(cleanIdx) ||
		!filepath.IsAbs(cleanCwd) || !filepath.IsAbs(cleanIdx) {
		return "", "", -1, ErrWorkspaceInvalid
	}
	if err := WithActiveConsoleUserFS(func() error {
		return winlock.RejectReparsePointPath(cleanCwd)
	}); err != nil {
		return "", "", -1, ErrWorkspaceNotAllowed
	}
	gitBin, err := resolveGitBinary()
	if err != nil {
		return "", "", -1, err
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), maxGitCommandTimeout)
		defer cancel()
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, maxGitCommandTimeout)
		defer cancel()
	}
	fullArgs := append([]string{"-C", cleanCwd}, args...)
	baseEnv := terminal.SanitizeChildEnv(os.Environ())
	proc, err := startStreamProcessWithEnvTransform(gitBin, fullArgs, cleanCwd, baseEnv, func(in []string) []string {
		return append(stripGitRepoOverrideEnv(in), "GIT_INDEX_FILE="+cleanIdx)
	})
	if err != nil {
		return "", "", -1, err
	}

	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			proc.Terminate()
		case <-doneCh:
		}
	}()
	var stdoutBuf, stderrBuf bytes.Buffer
	outDone, errDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(outDone)
		_, _ = io.Copy(&stdoutBuf, io.LimitReader(proc.Stdout(), maxGitOutputBytes))
		_, _ = io.Copy(io.Discard, proc.Stdout())
	}()
	go func() {
		defer close(errDone)
		_, _ = io.Copy(&stderrBuf, io.LimitReader(proc.Stderr(), 64*1024))
		_, _ = io.Copy(io.Discard, proc.Stderr())
	}()
	<-outDone
	<-errDone
	code, waitErr := proc.Wait()
	close(doneCh)
	if ctx.Err() != nil {
		return stdoutBuf.String(), stderrBuf.String(), code, ctx.Err()
	}
	return stdoutBuf.String(), stderrBuf.String(), code, waitErr
}

func resolveMainWorktreeRootFromWT(ctx context.Context, cleanWT string) string {
	out, _, code, err := runGitCommand(ctx, cleanWT, "worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return ""
	}
	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "worktree ") {
			return stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(strings.TrimPrefix(line, "worktree "))))
		}
	}
	return ""
}

// SnapshotWorktreeCommit captures both committed changes since baseRef AND any
// staged, unstaged, or untracked files inside wtPath into an immutable Git
// commit object (via an ephemeral temporary index, leaving wtPath's index,
// HEAD, and untracked working tree untouched so live git_diff inspection and
// subsequent turns remain side-effect-free), while excluding .deskpeer-* dirs.
func SnapshotWorktreeCommit(ctx context.Context, wtPath string) (commitSHA string, hasChanges bool, err error) {
	cleanWT := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(wtPath)))
	if cleanWT == "" || !filepath.IsAbs(cleanWT) || isWindowsUNCPath(cleanWT) {
		return "", false, ErrWorkspaceInvalid
	}
	if !isGitRepo(ctx, cleanWT) {
		return "", false, ErrNotGitRepo
	}
	ensureDeskPeerDirsExcluded(ctx, cleanWT)

	headOut, stderr, code, gErr := runGitCommand(ctx, cleanWT, "rev-parse", "--verify", "HEAD")
	if gErr != nil || code != 0 || strings.TrimSpace(headOut) == "" {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = "worktree has no HEAD commit"
		}
		return "", false, errors.New(msg)
	}
	headSHA := strings.TrimSpace(headOut)
	headTreeOut, _, tCode, tErr := runGitCommand(ctx, cleanWT, "rev-parse", "--verify", headSHA+"^{tree}")
	if tErr != nil || tCode != 0 {
		return "", false, errors.New("failed to resolve HEAD tree")
	}
	headTreeSHA := strings.TrimSpace(headTreeOut)

	gitDir, err := resolveWorktreeGitDir(ctx, cleanWT)
	if err != nil {
		return "", false, err
	}
	tempIdx := filepath.Join(gitDir, ".deskpeer-snap-idx-"+protocol.NewID()[:12])
	defer func() {
		_ = WithActiveConsoleUserFS(func() error {
			_ = os.Remove(tempIdx)
			_ = os.Remove(tempIdx + ".lock")
			return nil
		})
	}()

	if _, rStderr, rCode, rErr := runGitCommandWithIndex(ctx, cleanWT, tempIdx, "read-tree", headSHA); rErr != nil || rCode != 0 {
		return "", false, fmt.Errorf("snapshot read-tree failed: %s", strings.TrimSpace(rStderr))
	}
	addArgs := append([]string{"add", "-A", "--", "."}, collectUnignoredHiddenDeskPeerExcludes(ctx, cleanWT)...)
	if _, aStderr, aCode, aErr := runGitCommandWithIndex(ctx, cleanWT, tempIdx, addArgs...); aErr != nil || aCode != 0 {
		return "", false, fmt.Errorf("snapshot git add failed: %s", strings.TrimSpace(aStderr))
	}
	_, _, _, _ = runGitCommandWithIndex(ctx, cleanWT, tempIdx, "rm", "--cached", "-r", "--ignore-unmatch", "--", AttachmentsDirName, WorktreesDirName)

	treeOut, wStderr, wCode, wErr := runGitCommandWithIndex(ctx, cleanWT, tempIdx, "write-tree")
	if wErr != nil || wCode != 0 || strings.TrimSpace(treeOut) == "" {
		return "", false, fmt.Errorf("snapshot write-tree failed: %s", strings.TrimSpace(wStderr))
	}
	treeSHA := strings.TrimSpace(treeOut)

	commitSHA = headSHA
	if treeSHA != headTreeSHA {
		cOut, cStderr, cCode, cErr := runGitCommand(
			ctx,
			cleanWT,
			"-c", "user.name=DeskPeer Crew",
			"-c", "user.email=crew@deskpeer.local",
			"commit-tree", treeSHA, "-p", headSHA, "-m", "DeskPeer worktree snapshot",
		)
		if cErr != nil || cCode != 0 || strings.TrimSpace(cOut) == "" {
			return "", false, fmt.Errorf("snapshot commit-tree failed: %s", strings.TrimSpace(cStderr))
		}
		commitSHA = strings.TrimSpace(cOut)
	}

	baseSHA := readWorktreeBaseMarker(ctx, cleanWT)
	if baseSHA == "" {
		mainRoot := resolveMainWorktreeRootFromWT(ctx, cleanWT)
		if mainRoot != "" && !isSameResolvedDir(mainRoot, cleanWT) {
			resolvedRef := resolveWorktreeBaseRef(ctx, mainRoot, cleanWT)
			if bOut, _, bCode, bErr := runGitCommand(ctx, cleanWT, "rev-parse", "--verify", resolvedRef+"^{commit}"); bErr == nil && bCode == 0 {
				baseSHA = strings.TrimSpace(bOut)
			}
		}
	}
	if baseSHA == "" {
		baseSHA = headSHA
	}
	baseTreeOut, _, btCode, btErr := runGitCommand(ctx, cleanWT, "rev-parse", "--verify", baseSHA+"^{tree}")
	if btErr != nil || btCode != 0 {
		return commitSHA, commitSHA != baseSHA, nil
	}
	return commitSHA, treeSHA != strings.TrimSpace(baseTreeOut), nil
}

func isSameResolvedDir(a, b string) bool {
	ca := stripWindowsVerbatimPrefix(filepath.Clean(a))
	cb := stripWindowsVerbatimPrefix(filepath.Clean(b))
	if ra, err := filepath.EvalSymlinks(ca); err == nil {
		ca = stripWindowsVerbatimPrefix(filepath.Clean(ra))
	}
	if rb, err := filepath.EvalSymlinks(cb); err == nil {
		cb = stripWindowsVerbatimPrefix(filepath.Clean(rb))
	}
	return pathDedupKey(ca) == pathDedupKey(cb)
}
