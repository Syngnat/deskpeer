package filetransfer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ValidateAbsoluteHostPath validates and normalizes a local host filesystem
// path, rejecting relative paths, NUL bytes, UNC shares (\\host\share),
// Win32 device/extended paths (\\.\, \\?\), drive-relative Windows paths
// (C:foo), and NTFS Alternate Data Streams (file.txt:stream).
func ValidateAbsoluteHostPath(raw string) (string, error) {
	return ValidateAbsoluteHostPathForOS(runtime.GOOS, raw)
}

// ValidateAbsoluteHostPathForOS is the cross-platform testable core of
// ValidateAbsoluteHostPath.
func ValidateAbsoluteHostPathForOS(goos, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("path is required")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", errors.New("path contains NUL byte")
	}
	if goos == "windows" {
		if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
			return "", errors.New("UNC and device paths are not allowed")
		}
		if len(trimmed) < 2 || !isDriveLetterByte(trimmed[0]) || trimmed[1] != ':' {
			return "", errors.New("Windows path must be an absolute drive path")
		}
		if len(trimmed) == 2 {
			return strings.ToUpper(trimmed[:1]) + `:\`, nil
		}
		if trimmed[2] != '\\' && trimmed[2] != '/' {
			return "", errors.New("drive-relative Windows paths are not allowed")
		}
		if strings.ContainsRune(trimmed[2:], ':') {
			return "", errors.New("NTFS alternate data stream paths are not allowed")
		}
		norm := strings.ToUpper(trimmed[:1]) + ":" + strings.ReplaceAll(trimmed[2:], "/", `\`)
		if runtime.GOOS == "windows" {
			return filepath.Clean(norm), nil
		}
		return norm, nil
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(trimmed), nil
}

func isDriveLetterByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// ListRoots returns quick-access folders and mounted drives/volumes for the
// local host OS. The first entry is always the virtual "all_disks" root.
func ListRoots(homeDir, downloadDir string) []FSRoot {
	if strings.TrimSpace(homeDir) == "" {
		homeDir, _ = os.UserHomeDir()
	}
	roots := []FSRoot{
		{ID: "all_disks", Label: "All Disks", Path: "", Kind: "all"},
	}
	seenPaths := map[string]bool{"": true}
	addQuick := func(id, label, candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		info, err := os.Stat(candidate)
		if err != nil || !info.IsDir() {
			return
		}
		key := canonicalPathKey(candidate)
		if seenPaths[key] {
			return
		}
		seenPaths[key] = true
		roots = append(roots, FSRoot{
			ID:    id,
			Label: label,
			Path:  filepath.Clean(candidate),
			Kind:  "quick",
		})
	}
	if homeDir != "" {
		addQuick("desktop", "Desktop", filepath.Join(homeDir, "Desktop"))
		dl := strings.TrimSpace(downloadDir)
		if dl == "" {
			dl = filepath.Join(homeDir, "Downloads")
		} else if _, err := os.Stat(filepath.Join(homeDir, "Downloads")); err == nil {
			dl = filepath.Join(homeDir, "Downloads")
		}
		addQuick("downloads", "Downloads", dl)
		addQuick("documents", "Documents", filepath.Join(homeDir, "Documents"))
		addQuick("pictures", "Pictures", filepath.Join(homeDir, "Pictures"))
		addQuick("home", "Home", homeDir)
	}
	for _, drive := range listOSDrives() {
		key := canonicalPathKey(drive.Path)
		if seenPaths[key] {
			continue
		}
		seenPaths[key] = true
		roots = append(roots, drive)
	}
	return roots
}

// ListLocalDriveRoots returns canonical paths of all locally mounted OS drives
// or volumes (e.g. ["C:\\", "D:\\"] on Windows; ["/", "/Volumes/Data"] on
// macOS; ["/", "/mnt/data"] on Linux), skipping mapped remote network drives so
// synchronous stat/symlink validation never blocks on disconnected SMB shares.
func ListLocalDriveRoots() []string {
	drives := listOSDrives()
	out := make([]string, 0, len(drives))
	seen := make(map[string]bool, len(drives))
	for _, d := range drives {
		p := strings.TrimSpace(d.Path)
		if p == "" {
			continue
		}
		if runtime.GOOS == "windows" && strings.HasPrefix(d.Label, "Network Drive (") {
			continue
		}
		cleaned := filepath.Clean(p)
		key := canonicalPathKey(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	return out
}

// ListDir returns the sorted entries of path (or mounted drives when path=="").
func ListDir(path, homeDir, downloadDir string) (resolved, parent string, entries []FSEntry, err error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		drives := listOSDrives()
		entries = make([]FSEntry, 0, len(drives))
		for _, d := range drives {
			entries = append(entries, FSEntry{
				Name:  d.Label,
				Path:  d.Path,
				IsDir: true,
				Size:  d.TotalBytes,
			})
		}
		return "", "", entries, nil
	}
	cleaned, vErr := ValidateAbsoluteHostPath(trimmed)
	if vErr != nil {
		return trimmed, "", nil, vErr
	}
	dirEntries, err := os.ReadDir(cleaned)
	if err != nil {
		return cleaned, parentPathFor(cleaned), nil, err
	}
	entries = make([]FSEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		fullPath := filepath.Join(cleaned, name)
		info, statErr := de.Info()
		isDir := de.IsDir()
		var size, modTime int64
		if statErr == nil && info != nil {
			if info.Mode()&os.ModeSymlink != 0 {
				// Resolve symlink target once to know if it points to a directory.
				if targetInfo, err := os.Stat(fullPath); err == nil && targetInfo != nil {
					isDir = targetInfo.IsDir()
					if !isDir {
						size = targetInfo.Size()
					}
					modTime = targetInfo.ModTime().Unix()
				} else {
					modTime = info.ModTime().Unix()
				}
			} else {
				if !isDir {
					size = info.Size()
				}
				modTime = info.ModTime().Unix()
			}
		}
		entries = append(entries, FSEntry{
			Name:    name,
			Path:    fullPath,
			IsDir:   isDir,
			Size:    size,
			ModTime: modTime,
			Hidden:  strings.HasPrefix(name, "."),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li := strings.ToLower(entries[i].Name)
		lj := strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	return cleaned, parentPathFor(cleaned), entries, nil
}

// MakeDir creates a new directory named name inside parentDir.
func MakeDir(parentDir, name string) (FSEntry, error) {
	parentDir = strings.TrimSpace(parentDir)
	if parentDir == "" {
		return FSEntry{}, errors.New("select a directory first")
	}
	cleanParent, err := ValidateAbsoluteHostPath(parentDir)
	if err != nil {
		return FSEntry{}, err
	}
	safeName, err := SafeName(name)
	if err != nil {
		return FSEntry{}, err
	}
	target := filepath.Join(cleanParent, safeName)
	if err := os.Mkdir(target, 0o755); err != nil {
		return FSEntry{}, err
	}
	info, _ := os.Stat(target)
	var modTime int64
	if info != nil {
		modTime = info.ModTime().Unix()
	}
	return FSEntry{
		Name:    safeName,
		Path:    target,
		IsDir:   true,
		ModTime: modTime,
	}, nil
}

// RenamePath renames oldPath within its parent directory to newName without
// overwriting an existing sibling.
func RenamePath(oldPath, newName string) (string, error) {
	return RenamePathProtected(oldPath, newName, "")
}

// RenamePathProtected renames oldPath within its parent directory to newName,
// refusing to rename protected roots or homeDir and preserving case-only renames
// on case-insensitive filesystems (Windows / macOS APFS).
func RenamePathProtected(oldPath, newName, homeDir string) (string, error) {
	cleanedOld, err := ValidateAbsoluteHostPath(oldPath)
	if err != nil {
		return "", errors.New("cannot rename this path")
	}
	if IsProtectedRootPath(cleanedOld, homeDir) {
		return "", errors.New("cannot rename this path")
	}
	safeName, err := SafeName(newName)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(cleanedOld)
	newPath := filepath.Join(parent, safeName)
	if cleanedOld == newPath {
		return newPath, nil
	}
	oldInfo, err := os.Lstat(cleanedOld)
	if err != nil {
		return "", err
	}
	if existingInfo, statErr := os.Lstat(newPath); statErr == nil {
		// Allow case-only renames when old and new refer to the exact same inode/file.
		if !os.SameFile(oldInfo, existingInfo) {
			return "", errors.New("a file or folder with that name already exists")
		}
	}
	if err := os.Rename(cleanedOld, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}

// DeletePaths removes one or more files or directories while refusing to delete
// filesystem roots or the user's home directory itself.
func DeletePaths(paths []string, homeDir string) error {
	if len(paths) == 0 {
		return errors.New("no paths specified")
	}
	for _, raw := range paths {
		cleaned, err := ValidateAbsoluteHostPath(raw)
		if err != nil || IsProtectedRootPath(cleaned, homeDir) {
			return fmt.Errorf("refusing to delete protected path %q", raw)
		}
		if err := os.RemoveAll(cleaned); err != nil {
			return err
		}
	}
	return nil
}

// IsProtectedRootPath returns true for relative paths, filesystem roots, drive
// roots, or the user's home directory itself so destructive operations fail closed.
func IsProtectedRootPath(path, homeDir string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." || trimmed == ".." || trimmed == "/" || trimmed == `\` {
		return true
	}
	if !filepath.IsAbs(trimmed) && !(len(trimmed) >= 2 && isDriveLetterByte(trimmed[0]) && trimmed[1] == ':') {
		return true
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "/" || cleaned == `\` || cleaned == "." || cleaned == ".." {
		return true
	}
	// Windows drive roots ("C:", "C:\")
	if len(cleaned) == 2 && cleaned[1] == ':' {
		return true
	}
	if len(cleaned) == 3 && cleaned[1] == ':' && (cleaned[2] == '\\' || cleaned[2] == '/') {
		return true
	}
	if strings.TrimSpace(homeDir) != "" {
		cleanHome := filepath.Clean(homeDir)
		if canonicalPathKey(cleaned) == canonicalPathKey(cleanHome) {
			return true
		}
		if evalTarget, err := filepath.EvalSymlinks(cleaned); err == nil {
			evalHome := cleanHome
			if eh, hErr := filepath.EvalSymlinks(cleanHome); hErr == nil {
				evalHome = eh
			}
			if canonicalPathKey(evalTarget) == canonicalPathKey(evalHome) {
				return true
			}
		}
	}
	if parent := filepath.Dir(cleaned); parent == cleaned {
		return true
	}
	return false
}

// CollectTransferItems expands selected regular files and directories into an
// ordered transfer plan with validated forward-slash relative paths. Symlinks
// are skipped to prevent escaping or recursive loops.
func CollectTransferItems(paths []string) ([]TransferItem, int64, error) {
	return CollectTransferItemsContext(context.Background(), paths)
}

// CollectTransferItemsContext expands selected regular files and directories
// while respecting ctx cancellation and counting empty directories against the
// batch item cap.
func CollectTransferItemsContext(ctx context.Context, paths []string) ([]TransferItem, int64, error) {
	return CollectTransferItemsWithLimits(ctx, paths, MaxFileSize, MaxFolderTransferBytes)
}

// CollectTransferItemsWithLimits expands selected regular files and directories
// enforcing caller-chosen single-file and total-batch byte limits (e.g.
// LegacyMaxFileSize / LegacyMaxFolderTransferBytes for legacy peers).
func CollectTransferItemsWithLimits(ctx context.Context, paths []string, maxFileBytes, maxBatchBytes int64) ([]TransferItem, int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if maxFileBytes <= 0 || maxFileBytes > MaxFileSize {
		maxFileBytes = MaxFileSize
	}
	if maxBatchBytes <= 0 || maxBatchBytes > MaxFolderTransferBytes {
		maxBatchBytes = MaxFolderTransferBytes
	}
	if len(paths) == 0 {
		return nil, 0, errors.New("no files selected")
	}
	var items []TransferItem
	var totalBytes int64

	for _, raw := range paths {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		cleaned, err := ValidateAbsoluteHostPath(raw)
		if err != nil {
			return nil, 0, err
		}
		info, err := os.Lstat(cleaned)
		if err != nil {
			return nil, 0, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// Follow top-level symlink once only if it points to a regular file.
			resolved, statErr := os.Stat(cleaned)
			if statErr != nil || !resolved.Mode().IsRegular() {
				continue
			}
			info = resolved
		}
		baseName, err := SafeName(filepath.Base(cleaned))
		if err != nil {
			return nil, 0, err
		}
		if info.Mode().IsRegular() {
			if info.Size() > maxFileBytes {
				return nil, 0, fmt.Errorf("%s: file exceeds %s limit", baseName, formatByteLimit(maxFileBytes))
			}
			totalBytes += info.Size()
			if len(items)+1 > MaxFolderTransferFiles {
				return nil, 0, errors.New("too many files in transfer batch")
			}
			if totalBytes > maxBatchBytes {
				return nil, 0, fmt.Errorf("transfer batch exceeds %s limit", formatByteLimit(maxBatchBytes))
			}
			items = append(items, TransferItem{
				LocalPath: cleaned,
				RelPath:   baseName,
				Size:      info.Size(),
			})
			continue
		}
		if !info.IsDir() {
			continue
		}
		foundAnyInDir := false
		walkErr := filepath.WalkDir(cleaned, func(cur string, d fs.DirEntry, werr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if werr != nil {
				return nil // skip unreadable entries cleanly
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			relOS, err := filepath.Rel(cleaned, cur)
			if err != nil {
				return nil
			}
			if relOS == "." {
				return nil
			}
			relSlash := baseName + "/" + filepath.ToSlash(relOS)
			safeRel, err := SafeRelPath(relSlash)
			if err != nil {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				subEntries, _ := os.ReadDir(cur)
				if len(subEntries) == 0 {
					if len(items)+1 > MaxFolderTransferFiles {
						return errors.New("too many files in transfer batch")
					}
					foundAnyInDir = true
					items = append(items, TransferItem{
						LocalPath: cur,
						RelPath:   safeRel,
						IsDir:     true,
					})
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
			if fi.Size() > maxFileBytes {
				return fmt.Errorf("%s: file exceeds %s limit", safeRel, formatByteLimit(maxFileBytes))
			}
			totalBytes += fi.Size()
			if len(items)+1 > MaxFolderTransferFiles {
				return errors.New("too many files in transfer batch")
			}
			if totalBytes > maxBatchBytes {
				return fmt.Errorf("transfer batch exceeds %s limit", formatByteLimit(maxBatchBytes))
			}
			foundAnyInDir = true
			items = append(items, TransferItem{
				LocalPath: cur,
				RelPath:   safeRel,
				Size:      fi.Size(),
			})
			return nil
		})
		if walkErr != nil {
			return nil, 0, walkErr
		}
		if !foundAnyInDir {
			if len(items)+1 > MaxFolderTransferFiles {
				return nil, 0, errors.New("too many files in transfer batch")
			}
			items = append(items, TransferItem{
				LocalPath: cleaned,
				RelPath:   baseName,
				IsDir:     true,
			})
		}
	}
	if len(items) == 0 {
		return nil, 0, errors.New("no transferable files found")
	}
	return items, totalBytes, nil
}

func parentPathFor(cleaned string) string {
	if cleaned == "" || cleaned == "/" || cleaned == `\` {
		return ""
	}
	if runtime.GOOS == "windows" {
		if len(cleaned) == 3 && cleaned[1] == ':' && cleaned[2] == '\\' {
			return ""
		}
		if len(cleaned) == 2 && cleaned[1] == ':' {
			return ""
		}
	}
	parent := filepath.Dir(cleaned)
	if parent == cleaned || parent == "." {
		return ""
	}
	return parent
}

func canonicalPathKey(p string) string {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}
