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

// GitStatusInfo returns branch, ahead/behind counts, local branches, and
// staged/modified/untracked file lists for a validated Git workspace.
func GitStatusInfo(ctx context.Context, realCwd string) (protocol.AgentGitStatus, error) {
	if !isGitRepo(ctx, realCwd) {
		return protocol.AgentGitStatus{IsGitRepo: false}, ErrNotGitRepo
	}
	branchOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--abbrev-ref", "HEAD")
	headOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--short", "HEAD")
	branchesOut, _, _, _ := runGitCommand(ctx, realCwd, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	var branches []string
	for _, line := range strings.Split(strings.ReplaceAll(branchesOut, "\r\n", "\n"), "\n") {
		if b := strings.TrimSpace(line); b != "" && !strings.HasPrefix(b, "deskpeer-wt/") {
			branches = append(branches, b)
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

	statusOut, _, _, err := runGitCommand(ctx, realCwd, "status", "--porcelain=v1", "-uall")
	if err != nil {
		return protocol.AgentGitStatus{}, err
	}
	var staged, modified, untracked []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(statusOut, "\r\n", "\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		x, y := rawLine[0], rawLine[1]
		pathPart := strings.TrimSpace(rawLine[3:])
		if strings.HasPrefix(pathPart, `"`) && strings.HasSuffix(pathPart, `"`) && len(pathPart) >= 2 {
			if unq, uErr := strconv.Unquote(pathPart); uErr == nil {
				pathPart = unq
			}
		}
		if idx := strings.Index(pathPart, " -> "); idx >= 0 {
			pathPart = pathPart[idx+4:]
		}
		pathPart = filepath.ToSlash(pathPart)
		if strings.HasPrefix(pathPart, AttachmentsDirName+"/") || pathPart == AttachmentsDirName ||
			strings.HasPrefix(pathPart, WorktreesDirName+"/") || pathPart == WorktreesDirName {
			continue
		}
		if x == '?' && y == '?' {
			untracked = append(untracked, pathPart)
			continue
		}
		if x != ' ' && x != '?' {
			staged = append(staged, pathPart)
		}
		if y != ' ' && y != '?' {
			modified = append(modified, pathPart)
		}
	}

	return protocol.AgentGitStatus{
		IsGitRepo:      true,
		Branch:         strings.TrimSpace(branchOut),
		HeadSHA:        strings.TrimSpace(headOut),
		Branches:       branches,
		StagedFiles:    staged,
		ModifiedFiles:  modified,
		UntrackedFiles: untracked,
		Ahead:          ahead,
		Behind:         behind,
		Dirty:          len(staged) > 0 || len(modified) > 0 || len(untracked) > 0,
	}, nil
}

// GitStageFile stages or unstages a single workspace-relative path (or all files
// when relPath is "" or ".").
func GitStageFile(ctx context.Context, realCwd, relPath string, stage bool) error {
	if !isGitRepo(ctx, realCwd) {
		return ErrNotGitRepo
	}
	trimmed := strings.TrimSpace(relPath)
	all := trimmed == "" || trimmed == "." || trimmed == "*"
	var cleanRel string
	if !all {
		_, rel, err := ResolveWorkspaceFile(realCwd, trimmed)
		if err != nil && !errors.Is(err, ErrFileNotFound) {
			return err
		}
		if rel == "" {
			rel = filepath.ToSlash(filepath.Clean(trimmed))
			if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
				return ErrInvalidRelPath
			}
		}
		cleanRel = rel
	}
	var args []string
	if stage {
		if all {
			args = []string{"add", "-A"}
		} else {
			args = []string{"add", "--", cleanRel}
		}
	} else {
		if all {
			args = []string{"reset", "HEAD", "--"}
		} else {
			args = []string{"reset", "HEAD", "--", cleanRel}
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
