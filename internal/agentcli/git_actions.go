package agentcli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"syngnat.top/deskpeer/internal/protocol"
)

func validateGitBranchName(branch string) (string, error) {
	b := strings.TrimSpace(branch)
	if b == "" {
		return "", errors.New("branch name is required")
	}
	if len(b) > 128 {
		return "", errors.New("branch name is too long")
	}
	if strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") ||
		strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.Contains(b, "\\") ||
		strings.HasSuffix(b, ".lock") {
		return "", fmt.Errorf("invalid branch name %q", b)
	}
	for _, r := range b {
		if r == 0 || unicode.IsControl(r) || unicode.IsSpace(r) || r == '~' || r == '^' || r == ':' || r == '?' || r == '*' || r == '[' {
			return "", fmt.Errorf("invalid character in branch name %q", b)
		}
	}
	return b, nil
}

// GitStatusInfoInRoots validates realCwd against allowedRoots (when non-empty)
// and returns branch, ahead/behind counts, local branches, and staged/modified/
// untracked file lists strictly scoped to realCwd.
func GitStatusInfoInRoots(ctx context.Context, realCwd string, allowedRoots []string) (protocol.AgentGitStatus, error) {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, false)
	if err != nil {
		if errors.Is(err, ErrNotGitRepo) {
			return protocol.AgentGitStatus{IsGitRepo: false}, ErrNotGitRepo
		}
		return protocol.AgentGitStatus{}, err
	}
	return GitStatusInfo(ctx, validCwd)
}

const (
	maxGitStatusFilesPerList = 300
	maxGitStatusBranches     = 300
)

// GitStatusInfo returns branch, ahead/behind counts, local branches, and
// staged/modified/untracked file lists strictly scoped to a validated Git workspace.
func GitStatusInfo(ctx context.Context, realCwd string) (protocol.AgentGitStatus, error) {
	if !isGitRepo(ctx, realCwd) {
		return protocol.AgentGitStatus{IsGitRepo: false}, ErrNotGitRepo
	}
	prefixSlash := gitShowPrefixSlash(ctx, realCwd)
	branchOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--abbrev-ref", "HEAD")
	curBranch := strings.TrimSpace(branchOut)
	headOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--short", "HEAD")
	branchesOut, _, _, _ := runGitCommand(ctx, realCwd, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	var branches []string
	seenCurBranch := false
	for _, line := range strings.Split(strings.ReplaceAll(branchesOut, "\r\n", "\n"), "\n") {
		b := strings.TrimSpace(line)
		if b == "" || strings.HasPrefix(b, "deskpeer-wt/") {
			continue
		}
		if len(branches) < maxGitStatusBranches {
			branches = append(branches, b)
			if b == curBranch {
				seenCurBranch = true
			}
		} else if !seenCurBranch && b == curBranch && len(branches) > 0 {
			branches[len(branches)-1] = b
			seenCurBranch = true
		}
	}

	ahead, behind := 0, 0
	if abOut, _, code, err := runGitCommand(ctx, realCwd, "rev-list", "--left-right", "--count", "HEAD...@{upstream}"); err == nil && code == 0 {
		fields := strings.Fields(strings.TrimSpace(abOut))
		if len(fields) == 2 {
			ahead, _ = strconv.Atoi(fields[0])
			behind, _ = strconv.Atoi(fields[1])
		}
	}

	statusOut, _, _, err := runGitCommand(ctx, realCwd, "status", "--porcelain=v1", "-uall", "--", ".")
	if err != nil {
		return protocol.AgentGitStatus{}, err
	}
	var staged, modified, untracked []string
	dirty := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(statusOut, "\r\n", "\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		x, y := rawLine[0], rawLine[1]
		_, rawNew := parseGitPorcelainPaths(rawLine[3:])
		pathPart, ok := trimGitRepoPrefix(rawNew, prefixSlash)
		if !ok || isHiddenDeskPeerGitRelPath(pathPart) {
			continue
		}
		if x == '?' && y == '?' {
			dirty = true
			if len(untracked) < maxGitStatusFilesPerList {
				untracked = append(untracked, pathPart)
			}
			continue
		}
		if x != ' ' && x != '?' {
			dirty = true
			if len(staged) < maxGitStatusFilesPerList {
				staged = append(staged, pathPart)
			}
		}
		if y != ' ' && y != '?' {
			dirty = true
			if len(modified) < maxGitStatusFilesPerList {
				modified = append(modified, pathPart)
			}
		}
	}

	return protocol.AgentGitStatus{
		IsGitRepo:      true,
		Branch:         curBranch,
		HeadSHA:        strings.TrimSpace(headOut),
		Branches:       branches,
		StagedFiles:    staged,
		ModifiedFiles:  modified,
		UntrackedFiles: untracked,
		Ahead:          ahead,
		Behind:         behind,
		Dirty:          dirty,
	}, nil
}

// GitStageFileInRoots validates realCwd against allowedRoots (when non-empty)
// and stages or unstages relPath strictly within realCwd.
func GitStageFileInRoots(ctx context.Context, realCwd, relPath string, stage bool, allowedRoots []string) error {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, false)
	if err != nil {
		return err
	}
	return GitStageFile(ctx, validCwd, relPath, stage)
}

func hiddenDeskPeerDirPrefix(relSlash string) string {
	norm := strings.Trim(strings.ReplaceAll(strings.TrimSpace(relSlash), `\`, "/"), "/")
	if norm == "" {
		return ""
	}
	parts := strings.Split(norm, "/")
	for i, seg := range parts {
		if strings.EqualFold(seg, AttachmentsDirName) || strings.EqualFold(seg, WorktreesDirName) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

// collectUnignoredHiddenDeskPeerExcludes inspects unignored porcelain entries
// beneath realCwd and returns ":!<relDir>" pathspecs ONLY for hidden DeskPeer
// directories that are not already ignored by .git/info/exclude (e.g. if
// .git/info/exclude was unwritable/symlinked or overridden by .gitignore).
// Passing ":!<dir>" when <dir> IS already ignored causes Git's addIgnoredFile
// check to exit with code 1, so excluding only unignored matches keeps both
// normal and fallback paths working cleanly.
func collectUnignoredHiddenDeskPeerExcludes(ctx context.Context, realCwd string) []string {
	prefixSlash := gitShowPrefixSlash(ctx, realCwd)
	statusOut, _, code, err := runGitCommand(ctx, realCwd, "status", "--porcelain=v1", "-uall", "--", ".")
	if err != nil || code != 0 || strings.TrimSpace(statusOut) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var excludes []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(statusOut, "\r\n", "\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		_, rawNew := parseGitPorcelainPaths(rawLine[3:])
		pathPart, ok := trimGitRepoPrefix(rawNew, prefixSlash)
		if !ok {
			continue
		}
		dirPrefix := hiddenDeskPeerDirPrefix(pathPart)
		if dirPrefix == "" {
			continue
		}
		key := strings.ToLower(dirPrefix)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		excludes = append(excludes, ":!"+dirPrefix)
	}
	return excludes
}

// GitStageFile stages or unstages a single workspace-relative path (or all files
// inside realCwd when relPath is "", ".", or "*"), never staging hidden
// DeskPeer attachment/worktree directories.
func GitStageFile(ctx context.Context, realCwd, relPath string, stage bool) error {
	if !isGitRepo(ctx, realCwd) {
		return ErrNotGitRepo
	}
	trimmed := strings.TrimSpace(relPath)
	all := trimmed == "" || trimmed == "." || trimmed == "*"
	var cleanRel string
	if !all {
		if isHiddenDeskPeerGitRelPath(trimmed) {
			return ErrInvalidRelPath
		}
		_, rel, err := ResolveWorkspaceFile(realCwd, trimmed)
		if err != nil && !errors.Is(err, ErrFileNotFound) {
			return err
		}
		if rel == "" {
			rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.ReplaceAll(trimmed, `\`, "/"))))
			if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
				return ErrInvalidRelPath
			}
		}
		if isHiddenDeskPeerGitRelPath(rel) {
			return ErrInvalidRelPath
		}
		cleanRel = rel
	}

	var args []string
	if stage {
		ensureDeskPeerDirsExcluded(ctx, realCwd)
		if all {
			args = []string{"add", "-A", "--", "."}
			args = append(args, collectUnignoredHiddenDeskPeerExcludes(ctx, realCwd)...)
		} else {
			args = []string{"add", "--", cleanRel}
		}
	} else {
		_, _, headCode, _ := runGitCommand(ctx, realCwd, "rev-parse", "--verify", "--quiet", "HEAD")
		hasHead := headCode == 0
		if hasHead {
			if all {
				args = []string{"reset", "HEAD", "--", "."}
			} else {
				args = []string{"reset", "HEAD", "--", cleanRel}
			}
		} else {
			if all {
				args = []string{"rm", "--cached", "-r", "--ignore-unmatch", "--", "."}
			} else {
				args = []string{"rm", "--cached", "-r", "--ignore-unmatch", "--", cleanRel}
			}
		}
	}
	_, stderr, code, err := runGitCommand(ctx, realCwd, args...)
	if err != nil || code != 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return fmt.Errorf("git %s failed: %s", args[0], msg)
	}
	return nil
}

// GitCommitInRoots enforces that BOTH realCwd and the repository top-level root
// reside within allowedRoots (when non-empty) before creating a repository commit.
func GitCommitInRoots(ctx context.Context, realCwd, message string, allowedRoots []string) (string, error) {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, true)
	if err != nil {
		return "", err
	}
	return GitCommit(ctx, validCwd, message)
}

// GitCommit creates a local commit from staged changes with message.
func GitCommit(ctx context.Context, realCwd, message string) (string, error) {
	if !isGitRepo(ctx, realCwd) {
		return "", ErrNotGitRepo
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return "", errors.New("commit message is required")
	}
	if len(msg) > 4096 || strings.ContainsRune(msg, 0) {
		return "", errors.New("commit message is invalid or too long")
	}
	_, stderr, code, err := runGitCommand(ctx, realCwd, "commit", "-m", msg)
	if err != nil || code != 0 {
		errText := strings.TrimSpace(stderr)
		if errText == "" && err != nil {
			errText = err.Error()
		}
		return "", fmt.Errorf("git commit failed: %s", errText)
	}
	shaOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--short", "HEAD")
	return strings.TrimSpace(shaOut), nil
}

// GitCheckoutBranchInRoots enforces that BOTH realCwd and the repository
// top-level root reside within allowedRoots (when non-empty) before switching
// or creating a repository-wide branch.
func GitCheckoutBranchInRoots(ctx context.Context, realCwd, branch string, create bool, allowedRoots []string) (string, error) {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, true)
	if err != nil {
		return "", err
	}
	return GitCheckoutBranch(ctx, validCwd, branch, create)
}

// GitCheckoutBranch switches to an existing branch or creates a new branch when create=true.
func GitCheckoutBranch(ctx context.Context, realCwd, branch string, create bool) (string, error) {
	if !isGitRepo(ctx, realCwd) {
		return "", ErrNotGitRepo
	}
	cleanBranch, err := validateGitBranchName(branch)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(strings.ToLower(cleanBranch), worktreeBranchPrefix) {
		return "", fmt.Errorf("cannot check out DeskPeer-managed worktree branch %q directly", cleanBranch)
	}
	var args []string
	if create {
		args = []string{"checkout", "-b", cleanBranch, "--"}
	} else {
		_, _, refCode, refErr := runGitCommand(ctx, realCwd, "show-ref", "--verify", "--quiet", "refs/heads/"+cleanBranch)
		if refErr != nil || refCode != 0 {
			return "", fmt.Errorf("local branch %q does not exist", cleanBranch)
		}
		// Trailing "--" disambiguates branch refs from file paths so git checkout
		// can never silently discard uncommitted edits in a same-named file.
		args = []string{"checkout", cleanBranch, "--"}
	}
	_, stderr, code, err := runGitCommand(ctx, realCwd, args...)
	if err != nil || code != 0 {
		errText := strings.TrimSpace(stderr)
		if errText == "" && err != nil {
			errText = err.Error()
		}
		return "", fmt.Errorf("git checkout failed: %s", errText)
	}
	return cleanBranch, nil
}
