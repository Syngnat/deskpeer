//go:build !windows

package mcpsrv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

var unixSymlinkTmpSeq atomic.Uint64

// EnsureCLIOnPath creates or refreshes the `deskpeer` symlink in writable
// standard PATH directories on macOS and Linux so `deskpeer --mcp` works across
// synced MCP configs without OS-specific paths. It never overwrites non-DeskPeer
// files or third-party symlinks.
func EnsureCLIOnPath(opts PathCLIOptions) (PathCLIStatus, error) {
	pathCLIMu.Lock()
	defer pathCLIMu.Unlock()

	opts, explicitExe := resolvePathCLIOptions(opts)
	status := PathCLIStatus{
		Command:   PortableCommandName,
		TargetExe: opts.Executable,
	}
	if strings.TrimSpace(opts.Executable) == "" {
		return status, nil
	}
	if !explicitExe && isEphemeralOrDevExecutable(opts.Executable) {
		return status, nil
	}
	dirs := opts.CandidateDirs
	customDirs := len(dirs) > 0
	if !customDirs {
		dirs = defaultUnixCandidateDirs(opts.GOOS, opts.HomeDir)
	}
	return ensureUnixCLIOnPath(opts.Executable, opts.HomeDir, dirs, customDirs)
}

// InspectCLIOnPath checks whether `deskpeer` is currently linked/resolvable on
// PATH and targets opts.Executable (or any valid DeskPeer binary when empty).
func InspectCLIOnPath(opts PathCLIOptions) PathCLIStatus {
	opts, _ = resolvePathCLIOptions(opts)
	status := PathCLIStatus{
		Command:   PortableCommandName,
		TargetExe: opts.Executable,
	}
	dirs := opts.CandidateDirs
	customDirs := len(dirs) > 0
	if !customDirs {
		dirs = defaultUnixCandidateDirs(opts.GOOS, opts.HomeDir)
	}

	// If an unrelated third-party `deskpeer` binary appears earlier in PATH,
	// refuse to advertise portable `deskpeer` so MCP clients fall back safely
	// to DeskPeer's absolute executable path instead of invoking the wrong binary.
	pathEnv := opts.PathEnv
	if !customDirs && pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	if pathEnv != "" {
		if firstOnPath, ok := findFirstUnixExecutableInPath(pathEnv, PortableCommandName); ok {
			if !unixEntryMatchesTarget(firstOnPath, opts.Executable) {
				return status
			}
			status.Available = true
			status.InstalledPath = firstOnPath
			status.LinkedPaths = []string{firstOnPath}
		}
	}

	for _, dir := range dirs {
		linkPath := filepath.Join(dir, PortableCommandName)
		if unixEntryMatchesTarget(linkPath, opts.Executable) {
			already := false
			for _, p := range status.LinkedPaths {
				if p == linkPath {
					already = true
					break
				}
			}
			if !already {
				status.LinkedPaths = append(status.LinkedPaths, linkPath)
			}
		}
	}
	if len(status.LinkedPaths) > 0 {
		status.Available = true
		if status.InstalledPath == "" {
			status.InstalledPath = status.LinkedPaths[0]
		}
		return status
	}
	return status
}

func findFirstUnixExecutableInPath(pathEnv, name string) (string, bool) {
	for _, dir := range filepath.SplitList(pathEnv) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		fi, err := os.Stat(candidate)
		if err != nil || fi.IsDir() {
			continue
		}
		if fi.Mode()&0o111 == 0 {
			continue
		}
		return candidate, true
	}
	return "", false
}

// RemoveCLIFromPath removes DeskPeer-managed `deskpeer` symlinks from candidate
// PATH directories without touching unrelated binaries.
func RemoveCLIFromPath(opts PathCLIOptions) (bool, error) {
	pathCLIMu.Lock()
	defer pathCLIMu.Unlock()

	opts, explicitExe := resolvePathCLIOptions(opts)
	if !explicitExe && isEphemeralOrDevExecutable(opts.Executable) {
		return false, nil
	}
	dirs := opts.CandidateDirs
	if len(dirs) == 0 {
		dirs = defaultUnixCandidateDirs(opts.GOOS, opts.HomeDir)
	}
	removed := false
	var errs []error
	for _, dir := range dirs {
		linkPath := filepath.Join(dir, PortableCommandName)
		fi, err := os.Lstat(linkPath)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		resolvedTarget, ok := readlinkResolved(linkPath)
		if !ok {
			continue
		}
		if !IsDeskPeerBinaryPath(resolvedTarget) && (opts.Executable == "" || resolvedTarget != opts.Executable) {
			continue
		}
		if err := os.Remove(linkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed = true
	}
	return removed, errors.Join(errs...)
}

func ensureUnixCLIOnPath(targetExe, home string, dirs []string, customDirs bool) (PathCLIStatus, error) {
	status := PathCLIStatus{
		Command:   PortableCommandName,
		TargetExe: targetExe,
	}
	userLocalBin := ""
	if strings.TrimSpace(home) != "" {
		userLocalBin = filepath.Clean(filepath.Join(home, ".local", "bin"))
	}

	var lastErr error
	for _, dir := range dirs {
		cleanDir := filepath.Clean(dir)
		if cleanDir == "" {
			continue
		}
		info, statErr := os.Stat(cleanDir)
		if statErr != nil {
			if !errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			// Only auto-create ~/.local/bin (or explicit test candidate dirs), never
			// create /opt/homebrew/bin or /usr/local/bin on hosts that do not have them.
			if customDirs || (userLocalBin != "" && cleanDir == userLocalBin) {
				if mkErr := os.MkdirAll(cleanDir, 0o755); mkErr != nil {
					lastErr = mkErr
					continue
				}
			} else {
				continue
			}
		} else if !info.IsDir() {
			continue
		}

		linkPath := filepath.Join(cleanDir, PortableCommandName)
		linked, changed, err := upsertUnixDeskPeerSymlink(linkPath, targetExe)
		if err != nil {
			lastErr = err
			continue
		}
		if linked {
			status.LinkedPaths = append(status.LinkedPaths, linkPath)
			if changed {
				status.Changed = true
			}
		}
	}
	if len(status.LinkedPaths) > 0 {
		status.Available = true
		status.InstalledPath = status.LinkedPaths[0]
		return status, nil
	}
	return status, lastErr
}

func upsertUnixDeskPeerSymlink(linkPath, targetExe string) (linked bool, changed bool, err error) {
	fi, statErr := os.Lstat(linkPath)
	if statErr == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			// Regular file/dir already occupies this path; never clobber.
			return false, false, nil
		}
		existingResolved, ok := readlinkResolved(linkPath)
		if !ok {
			return false, false, nil
		}
		if existingResolved == targetExe {
			return true, false, nil
		}
		if !IsDeskPeerBinaryPath(existingResolved) {
			// Symlink belongs to a third-party tool; never clobber.
			return false, false, nil
		}
		tmpLink := fmt.Sprintf("%s.deskpeer-tmp-%d-%d", linkPath, os.Getpid(), unixSymlinkTmpSeq.Add(1))
		if err := os.Symlink(targetExe, tmpLink); err != nil {
			return false, false, err
		}
		if err := os.Rename(tmpLink, linkPath); err != nil {
			_ = os.Remove(tmpLink)
			return false, false, err
		}
		return true, true, nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return false, false, statErr
	}
	if err := os.Symlink(targetExe, linkPath); err != nil {
		return false, false, err
	}
	return true, true, nil
}

func readlinkResolved(linkPath string) (string, bool) {
	rawTarget, err := os.Readlink(linkPath)
	if err != nil || strings.TrimSpace(rawTarget) == "" {
		return "", false
	}
	if !filepath.IsAbs(rawTarget) {
		rawTarget = filepath.Join(filepath.Dir(linkPath), rawTarget)
	}
	if evaled, err := filepath.EvalSymlinks(rawTarget); err == nil && strings.TrimSpace(evaled) != "" {
		return evaled, true
	}
	return filepath.Clean(rawTarget), true
}

func unixEntryMatchesTarget(entryPath, expectedTarget string) bool {
	fi, err := os.Stat(entryPath)
	if err != nil || fi.IsDir() {
		return false
	}
	resolved, err := filepath.EvalSymlinks(entryPath)
	if err != nil {
		resolved = filepath.Clean(entryPath)
	}
	if strings.TrimSpace(expectedTarget) != "" {
		want := expectedTarget
		if wEval, wErr := filepath.EvalSymlinks(expectedTarget); wErr == nil && strings.TrimSpace(wEval) != "" {
			want = wEval
		}
		if resolved == want {
			return true
		}
		return false
	}
	return IsDeskPeerBinaryPath(resolved)
}
