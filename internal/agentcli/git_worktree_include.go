package agentcli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	// WorktreeIncludeFileName names the optional per-repository manifest of
	// untracked local files (such as .env or config/*.local.json) copied safely
	// into newly created DeskPeer worktrees without running any shell commands.
	WorktreeIncludeFileName           = ".worktreeinclude"
	MaxWorktreeIncludeConfigBytes     = 64 * 1024
	MaxWorktreeIncludeSingleFileBytes = 1 * 1024 * 1024
	MaxWorktreeIncludeTotalBytes      = 8 * 1024 * 1024
	maxWorktreeIncludeWalkEntries     = 25000
)

type worktreeIncludeCopyPlan struct {
	relSlash string
	srcPath  string
	perm     os.FileMode
}

// BootstrapWorktreeInclude reads an optional .worktreeinclude manifest in
// repoRoot (<= 64 KiB), resolves relative glob patterns strictly inside
// repoRoot, and copies only verified regular files (<= 1 MiB each, <= 8 MiB
// total, rejecting "..", absolute/UNC paths, .git, .deskpeer-*, and symlinks or
// Windows reparse points) into wtPath without ever executing shell commands.
func BootstrapWorktreeInclude(repoRoot, wtPath string) error {
	return bootstrapWorktreeInclude(repoRoot, wtPath, false)
}

// BootstrapWorktreeIncludeSkipExisting copies .worktreeinclude files from
// repoRoot into wtPath only when the destination file does not already exist in
// wtPath, preserving files already tracked or merged in wtPath.
func BootstrapWorktreeIncludeSkipExisting(repoRoot, wtPath string) error {
	return bootstrapWorktreeInclude(repoRoot, wtPath, true)
}

func bootstrapWorktreeInclude(repoRoot, wtPath string, skipExisting bool) error {
	cleanRepo := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(repoRoot)))
	cleanWT := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(wtPath)))
	if cleanRepo == "" || cleanWT == "" || !filepath.IsAbs(cleanRepo) || !filepath.IsAbs(cleanWT) {
		return ErrWorkspaceInvalid
	}
	if isWindowsUNCPath(cleanRepo) || isWindowsUNCPath(cleanWT) {
		return ErrWorkspaceNotAllowed
	}

	return WithActiveConsoleUserFS(func() error {
		realRepo, err := resolveSafeNonSymlinkDir(cleanRepo, "repository root")
		if err != nil {
			return err
		}
		realWT, err := resolveSafeNonSymlinkDir(cleanWT, "worktree path")
		if err != nil {
			return err
		}

		includePath := filepath.Join(realRepo, WorktreeIncludeFileName)
		if err := winlock.RejectReparsePointPath(includePath); err != nil {
			return fmt.Errorf(".worktreeinclude is a reparse point: %w", err)
		}
		incSt, lErr := os.Lstat(includePath)
		if errors.Is(lErr, os.ErrNotExist) {
			return nil
		}
		if lErr != nil {
			return lErr
		}
		if !incSt.Mode().IsRegular() {
			return errors.New("refusing non-regular or symlinked .worktreeinclude")
		}
		if incSt.Size() > MaxWorktreeIncludeConfigBytes {
			return fmt.Errorf(".worktreeinclude exceeds %d bytes", MaxWorktreeIncludeConfigBytes)
		}
		rawManifest, err := readSafeRegularFileBounded(includePath, MaxWorktreeIncludeConfigBytes)
		if err != nil {
			return err
		}

		patterns, err := parseWorktreeIncludePatterns(string(rawManifest))
		if err != nil || len(patterns) == 0 {
			return err
		}

		matchedSet := make(map[string]struct{})
		for _, pat := range patterns {
			hits, mErr := matchWorktreeIncludePatternInRoot(realRepo, pat)
			if mErr != nil {
				return mErr
			}
			for _, h := range hits {
				matchedSet[h] = struct{}{}
			}
		}
		if len(matchedSet) == 0 {
			return nil
		}

		relList := make([]string, 0, len(matchedSet))
		for rel := range matchedSet {
			relList = append(relList, rel)
		}
		sort.Strings(relList)

		plans := make([]worktreeIncludeCopyPlan, 0, len(relList))
		var totalBytes int64
		for _, relSlash := range relList {
			srcPath, info, ok := verifySafeWorkspaceRegularFile(realRepo, relSlash)
			if !ok {
				return fmt.Errorf("unsafe or non-regular file in .worktreeinclude: %s", relSlash)
			}
			if info.Size() > MaxWorktreeIncludeSingleFileBytes {
				return fmt.Errorf(".worktreeinclude file %s exceeds %d bytes (%d)", relSlash, MaxWorktreeIncludeSingleFileBytes, info.Size())
			}
			totalBytes += info.Size()
			if totalBytes > MaxWorktreeIncludeTotalBytes {
				return fmt.Errorf(".worktreeinclude total size exceeds %d bytes", MaxWorktreeIncludeTotalBytes)
			}
			if err := verifySafeDestinationTarget(realWT, relSlash); err != nil {
				return err
			}
			if skipExisting {
				dstPath := filepath.Join(realWT, filepath.FromSlash(relSlash))
				if _, lErr := os.Lstat(dstPath); lErr == nil {
					continue
				} else if !errors.Is(lErr, os.ErrNotExist) {
					return lErr
				}
			}
			perm := os.FileMode(0o600)
			if info.Mode()&0o100 != 0 {
				perm = 0o700
			}
			plans = append(plans, worktreeIncludeCopyPlan{relSlash: relSlash, srcPath: srcPath, perm: perm})
		}

		for _, item := range plans {
			data, rErr := readSafeRegularFileBounded(item.srcPath, MaxWorktreeIncludeSingleFileBytes)
			if rErr != nil {
				return rErr
			}
			if err := writeBootstrappedWorktreeFile(realWT, item.relSlash, data, item.perm); err != nil {
				return err
			}
		}
		return nil
	})
}

func resolveSafeNonSymlinkDir(dirPath, label string) (string, error) {
	if err := winlock.RejectReparsePointPath(dirPath); err != nil {
		return "", err
	}
	st, err := os.Lstat(dirPath)
	if err != nil {
		return "", err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is not a regular directory", label)
	}
	realPath, err := filepath.EvalSymlinks(dirPath)
	if err != nil {
		return "", err
	}
	return stripWindowsVerbatimPrefix(filepath.Clean(realPath)), nil
}

func parseWorktreeIncludePatterns(content string) ([]string, error) {
	var patterns []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.ContainsRune(line, 0) {
			return nil, errors.New(".worktreeinclude contains NUL byte")
		}
		if strings.HasPrefix(line, "/") || strings.HasPrefix(line, `\`) ||
			strings.HasPrefix(line, "//") || strings.HasPrefix(line, `\\`) ||
			(len(line) >= 2 && isASCIILetter(line[0]) && line[1] == ':') {
			return nil, fmt.Errorf(".worktreeinclude rejects absolute, drive, or UNC path %q", line)
		}
		slashed := strings.ReplaceAll(line, `\`, "/")
		for _, seg := range strings.Split(slashed, "/") {
			if seg == "" || seg == "." || seg == ".." || isForbiddenWorktreeIncludeSegment(seg) {
				return nil, fmt.Errorf(".worktreeinclude rejects unsafe path segment in %q", line)
			}
			if seg != "**" {
				if _, err := path.Match(seg, "probe"); err != nil {
					return nil, fmt.Errorf("invalid glob pattern %q: %w", line, err)
				}
			}
		}
		patterns = append(patterns, slashed)
	}
	return patterns, nil
}

func isForbiddenWorktreeIncludeSegment(seg string) bool {
	lower := strings.ToLower(strings.TrimSpace(seg))
	return lower == ".git" || strings.HasPrefix(lower, ".deskpeer-") ||
		strings.EqualFold(seg, WorktreesDirName) || strings.EqualFold(seg, AttachmentsDirName)
}

func matchWorktreeIncludePatternInRoot(realRepo, pat string) ([]string, error) {
	patSegs := strings.Split(pat, "/")
	if !strings.ContainsAny(pat, "*?[") {
		ok, err := checkLiteralWorktreeIncludeFile(realRepo, patSegs)
		if err != nil || !ok {
			return nil, err
		}
		return []string{pat}, nil
	}

	staticCount := 0
	for staticCount < len(patSegs) && !strings.ContainsAny(patSegs[staticCount], "*?[") {
		staticCount++
	}
	baseDir := realRepo
	for _, seg := range patSegs[:staticCount] {
		baseDir = filepath.Join(baseDir, seg)
		if winlock.IsReparsePoint(baseDir) {
			return nil, fmt.Errorf(".worktreeinclude refuses reparse point %s", seg)
		}
		st, err := os.Lstat(baseDir)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf(".worktreeinclude refuses symlink %s", seg)
		}
		if !st.IsDir() {
			return nil, nil
		}
	}

	hasDoubleStar := false
	for _, s := range patSegs[staticCount:] {
		if s == "**" {
			hasDoubleStar = true
		}
	}
	maxRelDepth := len(patSegs) - staticCount

	var matches []string
	visited := 0
	err := filepath.WalkDir(baseDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == baseDir {
			return walkErr
		}
		visited++
		if visited > maxWorktreeIncludeWalkEntries {
			return errors.New(".worktreeinclude glob walk exceeded entry budget")
		}
		name := d.Name()
		if isForbiddenWorktreeIncludeSegment(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relFromRepo, rErr := filepath.Rel(realRepo, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(relFromRepo)
		relSegs := strings.Split(relSlash, "/")
		if d.Type()&os.ModeSymlink != 0 || winlock.IsReparsePoint(p) {
			if matchGlobSegments(patSegs, relSegs) || couldGlobMatchDescendant(patSegs, relSegs) {
				return fmt.Errorf(".worktreeinclude refuses symlink or reparse point: %s", relSlash)
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if name == "node_modules" && (staticCount == 0 || !strings.EqualFold(patSegs[0], "node_modules")) {
				return filepath.SkipDir
			}
			if !hasDoubleStar && (len(relSegs)-staticCount) >= maxRelDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if matchGlobSegments(patSegs, relSegs) {
			info, iErr := d.Info()
			if iErr != nil {
				return iErr
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf(".worktreeinclude matched non-regular file: %s", relSlash)
			}
			matches = append(matches, relSlash)
		}
		return nil
	})
	return matches, err
}

func checkLiteralWorktreeIncludeFile(realRepo string, segs []string) (bool, error) {
	cur := realRepo
	for i, seg := range segs {
		cur = filepath.Join(cur, seg)
		if winlock.IsReparsePoint(cur) {
			return false, fmt.Errorf(".worktreeinclude refuses reparse point: %s", strings.Join(segs[:i+1], "/"))
		}
		st, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf(".worktreeinclude refuses symlink: %s", strings.Join(segs[:i+1], "/"))
		}
		if i < len(segs)-1 {
			if !st.IsDir() {
				return false, nil
			}
		} else if !st.Mode().IsRegular() {
			return false, fmt.Errorf(".worktreeinclude refuses non-regular target: %s", strings.Join(segs, "/"))
		}
	}
	return true, nil
}

func matchGlobSegments(pat, target []string) bool {
	if len(pat) == 0 {
		return len(target) == 0
	}
	if pat[0] == "**" {
		return matchGlobSegments(pat[1:], target) || (len(target) > 0 && matchGlobSegments(pat, target[1:]))
	}
	if len(target) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], target[0])
	return err == nil && ok && matchGlobSegments(pat[1:], target[1:])
}

func couldGlobMatchDescendant(pat, dirSegs []string) bool {
	for i, seg := range dirSegs {
		if i >= len(pat) {
			return false
		}
		if pat[i] == "**" {
			return true
		}
		if ok, err := path.Match(pat[i], seg); err != nil || !ok {
			return false
		}
	}
	return len(pat) > len(dirSegs)
}

func verifySafeDestinationTarget(realWT, relSlash string) error {
	cur := realWT
	segs := strings.Split(relSlash, "/")
	for i, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || isForbiddenWorktreeIncludeSegment(seg) {
			return fmt.Errorf("unsafe destination path %q", relSlash)
		}
		cur = filepath.Join(cur, seg)
		if winlock.IsReparsePoint(cur) {
			return fmt.Errorf("destination contains reparse point: %s", relSlash)
		}
		st, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 || (i < len(segs)-1 && !st.IsDir()) || (i == len(segs)-1 && !st.Mode().IsRegular()) {
			return fmt.Errorf("unsafe destination entry: %s", relSlash)
		}
	}
	return nil
}

func writeBootstrappedWorktreeFile(realWT, relSlash string, data []byte, perm os.FileMode) error {
	segs := strings.Split(relSlash, "/")
	parentDir := realWT
	if len(segs) > 1 {
		for _, seg := range segs[:len(segs)-1] {
			parentDir = filepath.Join(parentDir, seg)
			if err := os.MkdirAll(parentDir, 0o755); err != nil {
				return err
			}
		}
		verifiedDir, ok := verifySafeWorkspaceDirChain(realWT, segs[:len(segs)-1]...)
		if !ok {
			return fmt.Errorf("unsafe destination directory chain for %s", relSlash)
		}
		parentDir = verifiedDir
	}
	if err := verifySafeDestinationTarget(realWT, relSlash); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parentDir, ".deskpeer-wtinc-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, perm)
	if err := renameWithRetry(tmpName, filepath.Join(parentDir, segs[len(segs)-1])); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
