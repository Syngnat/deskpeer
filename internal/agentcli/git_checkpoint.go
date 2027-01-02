package agentcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

const maxStoredCheckpoints = 64

// GitCheckpoint captures a non-polluting pre-turn Git workspace snapshot
// using `git stash create` (no ref/branch/stash-list mutation) plus the set of
// pre-existing untracked files.
type GitCheckpoint struct {
	ID               string
	Cwd              string
	HeadSHA          string
	HasHEAD          bool
	StashSHA         string
	PreTurnUntracked map[string]struct{}
	OwnerSessionID   string
	ExternalGuest    bool
	CreatedAt        int64
}

// RollbackResult describes the files restored or removed by RollbackCheckpoint.
type RollbackResult struct {
	RestoredFiles []string
	RemovedFiles  []string
}

// CheckpointStore retains recent per-turn Git checkpoints in bounded FIFO order.
type CheckpointStore struct {
	mu    sync.Mutex
	order []string
	byID  map[string]*GitCheckpoint
}

// NewCheckpointStore creates an empty bounded CheckpointStore.
func NewCheckpointStore() *CheckpointStore {
	return &CheckpointStore{
		byID: make(map[string]*GitCheckpoint),
	}
}

// Put stores a checkpoint, evicting the oldest entry if capacity is reached.
func (s *CheckpointStore) Put(cp *GitCheckpoint) {
	if s == nil || cp == nil || cp.ID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.byID[cp.ID]; !exists {
		if len(s.order) >= maxStoredCheckpoints {
			oldest := s.order[0]
			s.order = s.order[1:]
			delete(s.byID, oldest)
		}
		s.order = append(s.order, cp.ID)
	}
	s.byID[cp.ID] = cp
}

// Get retrieves a checkpoint by ID.
func (s *CheckpointStore) Get(id string) (*GitCheckpoint, bool) {
	if s == nil || strings.TrimSpace(id) == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.byID[strings.TrimSpace(id)]
	return cp, ok
}

// CreateGitCheckpoint captures a lightweight pre-turn checkpoint for realCwd.
// Returns (nil, nil) if realCwd is not a Git repository.
func CreateGitCheckpoint(ctx context.Context, realCwd, checkpointID string) (*GitCheckpoint, error) {
	if !isGitRepo(ctx, realCwd) {
		return nil, nil
	}
	ensureDeskPeerDirsExcluded(ctx, realCwd)

	headOut, _, headCode, _ := runGitCommand(ctx, realCwd, "rev-parse", "HEAD")
	headSHA := strings.TrimSpace(headOut)
	hasHEAD := headCode == 0 && headSHA != ""

	stashSHA := ""
	if hasHEAD {
		out, _, code, err := runGitCommand(ctx, realCwd, "stash", "create")
		if err == nil && code == 0 {
			stashSHA = strings.TrimSpace(out)
		}
	}

	untrackedOut, _, _, err := runGitCommand(ctx, realCwd, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	untracked := make(map[string]struct{})
	for _, line := range strings.Split(strings.ReplaceAll(untrackedOut, "\r\n", "\n"), "\n") {
		p := filepath.ToSlash(strings.TrimSpace(line))
		if p != "" && !isHiddenDeskPeerGitRelPath(p) {
			untracked[p] = struct{}{}
		}
	}

	return &GitCheckpoint{
		ID:               checkpointID,
		Cwd:              realCwd,
		HeadSHA:          headSHA,
		HasHEAD:          hasHEAD,
		StashSHA:         stashSHA,
		PreTurnUntracked: untracked,
		CreatedAt:        time.Now().UTC().Unix(),
	}, nil
}

// RollbackGitCheckpoint restores tracked files and HEAD/index back to the
// pre-turn state (undoing agent commits and newly staged files) and removes
// untracked files and symlinks created after the checkpoint (excluding
// .deskpeer-attachments and .deskpeer-worktrees).
func RollbackGitCheckpoint(ctx context.Context, cp *GitCheckpoint) (RollbackResult, error) {
	if cp == nil {
		return RollbackResult{}, ErrCheckpointNotFound
	}
	if !isGitRepo(ctx, cp.Cwd) {
		return RollbackResult{}, ErrNotGitRepo
	}

	headSHA := strings.TrimSpace(cp.HeadSHA)
	stashSHA := strings.TrimSpace(cp.StashSHA)
	targetRef := stashSHA
	if targetRef == "" && cp.HasHEAD {
		if headSHA != "" {
			targetRef = headSHA
		} else {
			targetRef = "HEAD"
		}
	}

	// Snapshot currently modified/deleted/renamed tracked files relative to the
	// checkpoint target before resetting HEAD/index. Newly added files (status "A")
	// that did not exist in targetRef become untracked on reset and are reported in
	// RemovedFiles when deleted below.
	var restored []string
	seenRestored := make(map[string]struct{})
	if targetRef != "" {
		diffOut, _, code, err := runGitCommand(ctx, cp.Cwd, "diff", "--name-status", targetRef)
		if err == nil && code == 0 {
			for _, rawLine := range strings.Split(strings.ReplaceAll(diffOut, "\r\n", "\n"), "\n") {
				line := strings.TrimSpace(rawLine)
				if line == "" {
					continue
				}
				fields := strings.Split(line, "\t")
				if len(fields) < 2 {
					continue
				}
				statusCode := strings.ToUpper(strings.TrimSpace(fields[0]))
				if strings.HasPrefix(statusCode, "A") {
					continue
				}
				p := filepath.ToSlash(strings.TrimSpace(fields[len(fields)-1]))
				if p == "" || isHiddenDeskPeerGitRelPath(p) {
					continue
				}
				if _, dup := seenRestored[p]; !dup {
					seenRestored[p] = struct{}{}
					restored = append(restored, p)
				}
			}
		}
	}

	switch {
	case cp.HasHEAD && headSHA != "":
		// Reset HEAD and the Git index back to cp.HeadSHA first (--mixed leaves
		// working-tree files intact so PreTurnUntracked files that an agent staged
		// or committed are demoted back to untracked rather than deleted, while
		// agent-added files become untracked and are cleaned up below).
		if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "reset", "--mixed", headSHA); err != nil || code != 0 {
			return RollbackResult{}, fmt.Errorf("git reset to checkpoint HEAD failed: %s", strings.TrimSpace(errOut))
		}
		if stashSHA != "" {
			if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "checkout", stashSHA, "--", "."); err != nil || code != 0 {
				return RollbackResult{}, fmt.Errorf("git checkout stash snapshot failed: %s", strings.TrimSpace(errOut))
			}
			// Best-effort restore of pre-turn staged vs unstaged index split from stash^2.
			_, _, _, _ = runGitCommand(ctx, cp.Cwd, "reset", stashSHA+"^2", "--", ".")
		} else {
			if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "checkout", headSHA, "--", "."); err != nil || code != 0 {
				return RollbackResult{}, fmt.Errorf("git checkout checkpoint HEAD failed: %s", strings.TrimSpace(errOut))
			}
		}
	case stashSHA != "":
		if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "checkout", stashSHA, "--", "."); err != nil || code != 0 {
			return RollbackResult{}, fmt.Errorf("git checkout stash snapshot failed: %s", strings.TrimSpace(errOut))
		}
	case cp.HasHEAD:
		if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "reset", "--mixed", "HEAD"); err != nil || code != 0 {
			return RollbackResult{}, fmt.Errorf("git reset HEAD failed: %s", strings.TrimSpace(errOut))
		}
		if _, errOut, code, err := runGitCommand(ctx, cp.Cwd, "checkout", "HEAD", "--", "."); err != nil || code != 0 {
			return RollbackResult{}, fmt.Errorf("git checkout HEAD failed: %s", strings.TrimSpace(errOut))
		}
	default:
		// Checkpoint was taken on an unborn branch (no HEAD commit yet). Undo any
		// initial commit or staged additions made during the turn so newly created
		// files revert to untracked and are removed below.
		if _, _, curHeadCode, _ := runGitCommand(ctx, cp.Cwd, "rev-parse", "--verify", "--quiet", "HEAD"); curHeadCode == 0 {
			if symOut, _, symCode, _ := runGitCommand(ctx, cp.Cwd, "symbolic-ref", "-q", "HEAD"); symCode == 0 && strings.TrimSpace(symOut) != "" {
				_, _, _, _ = runGitCommand(ctx, cp.Cwd, "update-ref", "-d", strings.TrimSpace(symOut))
			} else {
				_, _, _, _ = runGitCommand(ctx, cp.Cwd, "update-ref", "-d", "HEAD")
			}
		}
		_, _, _, _ = runGitCommand(ctx, cp.Cwd, "rm", "--cached", "-r", "--ignore-unmatch", "--", ".")
	}

	untrackedOut, _, _, err := runGitCommand(ctx, cp.Cwd, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return RollbackResult{RestoredFiles: restored}, err
	}
	var removed []string
	for _, line := range strings.Split(strings.ReplaceAll(untrackedOut, "\r\n", "\n"), "\n") {
		rel := strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(line)), "/")
		if rel == "" || isHiddenDeskPeerGitRelPath(rel) {
			continue
		}
		if _, existed := cp.PreTurnUntracked[rel]; existed {
			continue
		}
		if safeRel, rmOK := removeUntrackedCheckpointEntry(cp.Cwd, rel); rmOK {
			removed = append(removed, safeRel)
		}
	}

	return RollbackResult{
		RestoredFiles: restored,
		RemovedFiles:  removed,
	}, nil
}

// removeUntrackedCheckpointEntry deletes an untracked regular file or untracked
// symlink/reparse leaf inside realCwd (without following the leaf link) after
// verifying that every ancestor directory under realCwd is a real non-symlink,
// non-reparse directory.
func removeUntrackedCheckpointEntry(realCwd, rawRelPath string) (string, bool) {
	cleanCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	if cleanCwd == "" || isWindowsUNCPath(cleanCwd) || !filepath.IsAbs(cleanCwd) {
		return "", false
	}
	norm := strings.TrimSpace(strings.ReplaceAll(rawRelPath, `\`, "/"))
	if norm == "" || strings.HasPrefix(norm, "/") || strings.ContainsRune(norm, 0) {
		return "", false
	}
	cleanedRel := filepath.Clean(filepath.FromSlash(norm))
	if !isSafeRelSubpath(cleanedRel) || cleanedRel == "." {
		return "", false
	}
	parts := strings.Split(filepath.ToSlash(cleanedRel), "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}

	var outRel string
	removed := false
	_ = WithActiveConsoleUserFS(func() error {
		if winlock.RejectReparsePointPath(cleanCwd) != nil {
			return nil
		}
		realBase, bErr := filepath.EvalSymlinks(cleanCwd)
		if bErr != nil {
			return nil
		}
		realBase = stripWindowsVerbatimPrefix(filepath.Clean(realBase))
		if isWindowsUNCPath(realBase) || winlock.RejectReparsePointPath(realBase) != nil {
			return nil
		}

		parentDir := realBase
		if len(parts) > 1 {
			var ok bool
			parentDir, ok = verifySafeWorkspaceDirChain(realBase, parts[:len(parts)-1]...)
			if !ok {
				return nil
			}
		}
		realParent, pErr := filepath.EvalSymlinks(parentDir)
		if pErr != nil {
			return nil
		}
		realParent = stripWindowsVerbatimPrefix(filepath.Clean(realParent))
		if !isPathWithinRoot(realBase, realParent) {
			return nil
		}

		leafName := parts[len(parts)-1]
		target := filepath.Join(realParent, leafName)
		info, lErr := os.Lstat(target)
		if lErr != nil {
			if errors.Is(lErr, os.ErrNotExist) {
				return nil
			}
			return lErr
		}
		isLinkOrReparse := info.Mode()&os.ModeSymlink != 0 || winlock.IsReparsePoint(target)
		if !isLinkOrReparse && !info.Mode().IsRegular() {
			return nil
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		rel, rErr := filepath.Rel(realBase, target)
		if rErr != nil || !isSafeRelSubpath(rel) || rel == "." {
			return nil
		}
		outRel = filepath.ToSlash(rel)
		removed = true

		// Best-effort prune of empty untracked parent directories created inside realBase.
		for cur := realParent; cur != realBase && isPathWithinRoot(realBase, cur); cur = filepath.Dir(cur) {
			if os.Remove(cur) != nil {
				break
			}
		}
		return nil
	})
	return outRel, removed
}
