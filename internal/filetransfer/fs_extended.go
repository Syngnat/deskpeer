package filetransfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	MaxStatHashBytes     = 16 << 20 // 16 MiB cap for inline SHA-256 calculation
	MaxPatchFileBytes    = 2 << 20  // 2 MiB cap for in-place text patching
	MaxSearchResultsCap  = 200
	DefaultSearchResults = 50
	maxSearchWalkDepth   = 8
	maxSearchVisited     = 5000
)

// StatResult describes metadata for a single host path.
type StatResult struct {
	Entry  FSEntry
	SHA256 string
}

func isDarwinOSRootSymlinkTarget(goos, cur, target string) bool {
	if goos != "darwin" {
		return false
	}
	switch cur {
	case "/var":
		return target == "private/var" || target == "/private/var"
	case "/tmp":
		return target == "private/tmp" || target == "/private/tmp"
	default:
		return false
	}
}

func isDarwinOSRootSymlink(cur string) bool {
	if runtime.GOOS != "darwin" || (cur != "/var" && cur != "/tmp") {
		return false
	}
	target, err := os.Readlink(cur)
	if err != nil {
		return false
	}
	return isDarwinOSRootSymlinkTarget(runtime.GOOS, cur, target)
}

// rejectSymlinkOrReparseChain verifies that neither clean nor any existing
// ancestor directory component is a symlink (Unix/Windows) or NTFS junction.
// macOS standard OS root symlinks (/var -> private/var, /tmp -> private/tmp)
// are permitted solely as ancestor directories so paths under t.TempDir() and
// /tmp remain usable while still blocking all user-created symlinks.
func rejectSymlinkOrReparseChain(clean string) error {
	if err := winlock.RejectReparsePointPath(clean); err != nil {
		return err
	}
	cur := clean
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				if cur == clean || !isDarwinOSRootSymlink(cur) {
					return fmt.Errorf("symlink path component is not allowed: %s", cur)
				}
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur || parent == "" {
			break
		}
		cur = parent
	}
	return nil
}

// StatHostPath inspects a single absolute host path and optionally computes
// SHA-256 for regular files <= MaxStatHashBytes.
func StatHostPath(rawPath string, computeHash bool) (StatResult, error) {
	clean, err := ValidateAbsoluteHostPath(rawPath)
	if err != nil {
		return StatResult{}, err
	}
	if err := rejectSymlinkOrReparseChain(clean); err != nil {
		return StatResult{}, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return StatResult{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return StatResult{}, errors.New("symlink paths are not allowed")
	}
	entry := FSEntry{
		Name:     filepath.Base(clean),
		Path:     clean,
		IsDir:    info.IsDir(),
		Size:     info.Size(),
		ModTime:  info.ModTime().UTC().Unix(),
		ReadOnly: !info.IsDir() && info.Mode().Perm()&0o222 == 0,
	}
	if entry.Name == "" || entry.Name == "." {
		entry.Name = clean
	}
	res := StatResult{Entry: entry}
	if computeHash && info.Mode().IsRegular() && info.Size() <= MaxStatHashBytes {
		f, err := os.Open(clean)
		if err == nil {
			defer f.Close()
			h := sha256.New()
			if _, cErr := io.Copy(h, io.LimitReader(f, MaxStatHashBytes+1)); cErr == nil {
				res.SHA256 = hex.EncodeToString(h.Sum(nil))
			}
		}
	}
	return res, nil
}

// SearchHostFiles recursively searches under rawRoot for entries whose name or
// relative path matches query (case-insensitive substring or filepath.Match
// glob when query contains '*' or '?'). Strictly bounded by depth, visited
// count, and maxResults; never follows symlinks or NTFS junctions.
func SearchHostFiles(ctx context.Context, rawRoot, query string, maxResults int) ([]FSEntry, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	root, err := ValidateAbsoluteHostPath(rawRoot)
	if err != nil {
		return nil, false, err
	}
	if err := rejectSymlinkOrReparseChain(root); err != nil {
		return nil, false, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, false, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, false, errors.New("search root must be a regular directory")
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, false, errors.New("search query is required")
	}
	if maxResults <= 0 {
		maxResults = DefaultSearchResults
	} else if maxResults > MaxSearchResultsCap {
		maxResults = MaxSearchResultsCap
	}
	qLower := strings.ToLower(q)
	isGlob := strings.ContainsAny(qLower, "*?")

	var results []FSEntry
	visited := 0
	truncated := false
	errStop := errors.New("search_stop")

	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if wErr != nil {
			return nil
		}
		if p == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || winlock.IsReparsePoint(p) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/") + 1
		if depth > maxSearchWalkDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		visited++
		if visited > maxSearchVisited {
			truncated = true
			return errStop
		}

		name := d.Name()
		nameLower := strings.ToLower(name)
		relLower := strings.ToLower(filepath.ToSlash(rel))
		matched := false
		if isGlob {
			if ok, _ := filepath.Match(qLower, nameLower); ok {
				matched = true
			} else if ok, _ := filepath.Match(qLower, relLower); ok {
				matched = true
			}
		} else {
			matched = strings.Contains(nameLower, qLower) || strings.Contains(relLower, qLower)
		}
		if !matched {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		results = append(results, FSEntry{
			Name:     name,
			Path:     p,
			IsDir:    d.IsDir(),
			Size:     fi.Size(),
			ModTime:  fi.ModTime().UTC().Unix(),
			ReadOnly: !d.IsDir() && fi.Mode().Perm()&0o222 == 0,
		})
		if len(results) >= maxResults {
			truncated = true
			return errStop
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, errStop) {
		return results, truncated, walkErr
	}
	return results, truncated, nil
}

// PatchTextFile performs an atomic search-and-replace patch on a UTF-8 text
// file (<= MaxPatchFileBytes), refusing binary/NUL files and symlinks.
func PatchTextFile(rawPath, oldText, newText string, replaceAll bool) (StatResult, int, error) {
	if oldText == "" {
		return StatResult{}, 0, errors.New("old_text is required")
	}
	clean, err := ValidateAbsoluteHostPath(rawPath)
	if err != nil {
		return StatResult{}, 0, err
	}
	if err := rejectSymlinkOrReparseChain(clean); err != nil {
		return StatResult{}, 0, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return StatResult{}, 0, err
	}
	if !info.Mode().IsRegular() {
		return StatResult{}, 0, errors.New("patch target must be a regular file")
	}
	if info.Size() > MaxPatchFileBytes {
		return StatResult{}, 0, fmt.Errorf("file exceeds %d-byte patch limit", MaxPatchFileBytes)
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return StatResult{}, 0, err
	}
	if int64(len(raw)) > MaxPatchFileBytes {
		return StatResult{}, 0, fmt.Errorf("file exceeds %d-byte patch limit", MaxPatchFileBytes)
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return StatResult{}, 0, errors.New("refusing to patch binary file containing NUL bytes")
	}
	src := string(raw)
	count := strings.Count(src, oldText)
	if count == 0 {
		return StatResult{}, 0, errors.New("old_text not found in file")
	}
	var updated string
	replaced := 1
	if replaceAll {
		updated = strings.ReplaceAll(src, oldText, newText)
		replaced = count
	} else {
		updated = strings.Replace(src, oldText, newText, 1)
	}
	if len(updated) > MaxPatchFileBytes*2 {
		return StatResult{}, 0, errors.New("patched output exceeds safe size limit")
	}

	dir := filepath.Dir(clean)
	tmp, err := os.CreateTemp(dir, ".deskpeer-patch-*.tmp")
	if err != nil {
		return StatResult{}, 0, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(updated); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return StatResult{}, 0, err
	}
	_ = tmp.Chmod(info.Mode().Perm())
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return StatResult{}, 0, err
	}
	if err := os.Rename(tmpName, clean); err != nil {
		_ = os.Remove(tmpName)
		return StatResult{}, 0, err
	}
	stat, statErr := StatHostPath(clean, true)
	return stat, replaced, statErr
}

// ValidateSafeDeletePathForOS rejects filesystem roots, user home roots, and
// critical OS directories before any AI-triggered deletion.
func ValidateSafeDeletePathForOS(goos, rawPath, homeDir string) (string, error) {
	clean, err := ValidateAbsoluteHostPathForOS(goos, rawPath)
	if err != nil {
		return "", err
	}
	norm := strings.ToLower(strings.TrimRight(strings.ReplaceAll(clean, `\`, "/"), "/"))
	if norm == "" {
		return "", errors.New("refusing to delete filesystem root")
	}
	if goos == "windows" {
		if len(norm) == 2 && norm[1] == ':' {
			return "", errors.New("refusing to delete drive root")
		}
		if len(norm) >= 2 && norm[1] == ':' {
			rest := norm[2:]
			if rest == "/windows" || strings.HasPrefix(rest, "/windows/") {
				return "", fmt.Errorf("refusing to delete protected system path: %s", clean)
			}
			for _, protected := range []string{
				"/program files",
				"/program files (x86)",
				"/programdata",
				"/users",
			} {
				if rest == protected {
					return "", fmt.Errorf("refusing to delete protected system path: %s", clean)
				}
			}
		}
	} else {
		for _, prefixProtected := range []string{
			"/etc", "/private/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64",
			"/boot", "/dev", "/proc", "/sys", "/system",
		} {
			if norm == prefixProtected || strings.HasPrefix(norm, prefixProtected+"/") {
				return "", fmt.Errorf("refusing to delete protected system path: %s", clean)
			}
		}
		for _, exactProtected := range []string{
			"/var", "/private/var", "/tmp", "/private/tmp", "/library", "/applications", "/users", "/home", "/root",
		} {
			if norm == exactProtected {
				return "", fmt.Errorf("refusing to delete protected system path: %s", clean)
			}
		}
	}
	if h := strings.TrimSpace(homeDir); h != "" {
		if cleanHome, hErr := ValidateAbsoluteHostPathForOS(goos, h); hErr == nil {
			normHome := strings.ToLower(strings.TrimRight(strings.ReplaceAll(cleanHome, `\`, "/"), "/"))
			if norm == normHome {
				return "", errors.New("refusing to delete user home directory")
			}
		}
	}
	return clean, nil
}

// SafeDeleteHostPath validates the path against protected roots/symlinks and
// moves it to the OS Trash/Recycle Bin when useTrash is true (never silently
// falling back to permanent deletion when movePathToOSTrash fails).
func SafeDeleteHostPath(rawPath, homeDir string, useTrash bool) (trashed bool, err error) {
	clean, err := ValidateSafeDeletePathForOS(runtime.GOOS, rawPath, homeDir)
	if err != nil {
		return false, err
	}
	if err := rejectSymlinkOrReparseChain(clean); err != nil {
		return false, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("refusing to delete symlink path")
	}
	if useTrash {
		if err := movePathToOSTrash(clean, homeDir); err != nil {
			return false, fmt.Errorf("move to OS trash failed (retry with use_trash=false to delete permanently): %w", err)
		}
		return true, nil
	}
	if err := os.RemoveAll(clean); err != nil {
		return false, err
	}
	return false, nil
}

// MoveHostPath moves or renames rawOld to rawNew on the host filesystem,
// blocking protected roots/home/system paths, symlinks, reparse points, and
// accidental overwrites of an existing destination path.
func MoveHostPath(rawOld, rawNew, homeDir string) (string, error) {
	cleanOld, err := ValidateSafeDeletePathForOS(runtime.GOOS, rawOld, homeDir)
	if err != nil {
		return "", err
	}
	cleanNew, err := ValidateAbsoluteHostPath(rawNew)
	if err != nil {
		return "", err
	}
	if cleanOld == cleanNew {
		return cleanNew, nil
	}
	if err := rejectSymlinkOrReparseChain(cleanOld); err != nil {
		return "", err
	}
	if err := rejectSymlinkOrReparseChain(cleanNew); err != nil {
		return "", err
	}
	info, err := os.Lstat(cleanOld)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("refusing to move symlink path")
	}
	if _, statErr := os.Lstat(cleanNew); statErr == nil {
		return "", errors.New("destination path already exists")
	}
	parentDir := filepath.Dir(cleanNew)
	var parentInfo os.FileInfo
	if isDarwinOSRootSymlink(parentDir) {
		parentInfo, err = os.Stat(parentDir)
	} else {
		parentInfo, err = os.Lstat(parentDir)
	}
	if err != nil || !parentInfo.IsDir() {
		return "", errors.New("destination parent directory does not exist")
	}
	if err := os.Rename(cleanOld, cleanNew); err != nil {
		return "", err
	}
	return cleanNew, nil
}
