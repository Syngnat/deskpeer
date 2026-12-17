package updatecache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// extractedFileRecord captures the expected integrity of a single regular file
// written during tar.gz extraction so we can verify antivirus / security tools
// did not silently remove or corrupt any file before modifying targetDir.
type extractedFileRecord struct {
	relPath string
	size    int64
	sha256  [sha256.Size]byte
}

var (
	// testHookAfterPlace is an optional test-only observer invoked after all
	// entries have been placed into targetDir and before old backups are cleaned.
	testHookAfterPlace func(targetDir, oldDir string)
	// renameFn defaults to retryRename and can be overridden in unit tests to
	// deterministically simulate Windows directory locks or rollback failures.
	renameFn = retryRename
	// caseInsensitiveFS defaults to Windows semantics and can be overridden in tests.
	caseInsensitiveFS = runtime.GOOS == "windows"
	// keepOldExeBackupsUntilRestart preserves moved-aside core executable backups
	// in .update-staging/old on Windows until the updated binary actually boots
	// and calls CleanStagingLeftoversAsync.
	keepOldExeBackupsUntilRestart = runtime.GOOS == "windows"
)

func entryKey(name string) string {
	if caseInsensitiveFS {
		return strings.ToLower(name)
	}
	return name
}

// isProtectedInstallEntry reports whether a top-level install entry must never
// be deleted by obsolete-file (.mygo-files) pruning.
// Note: Desktop packages on Windows, macOS, and Linux consolidated deskpeer-agent
// into the unified DeskPeer executable (--agent), so retired deskpeer-agent /
// deskpeer-agent.exe entries are intentionally allowed to be pruned on desktop
// upgrades. Standalone headless Linux deskpeer-agent installs remain protected
// whenever deskpeer-agent is the running executable via isPrimaryExecutableEntry.
func isProtectedInstallEntry(name string) bool {
	if sameEntryName(name, StagingDirName) || name == mygoFileListName {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "deskpeer.exe", "deskpeer-service.exe", "uninstall.exe", "deskpeer":
		return true
	default:
		return false
	}
}

func isCoreExecutableEntry(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "deskpeer.exe", "deskpeer-service.exe", "deskpeer":
		return true
	default:
		return false
	}
}

func isPrimaryExecutableEntry(name, running string) bool {
	if running != "" && sameEntryName(name, running) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "deskpeer.exe", "deskpeer":
		return true
	default:
		return false
	}
}

// verifyExtractedFiles re-checks every extracted regular file (and any entries
// listed in the archive's .mygo-files) before touching targetDir. If Windows
// Defender or third-party AV quarantined a freshly unpacked executable, this
// fails closed before the existing installation is modified.
func verifyExtractedFiles(unpackedDir string, records []extractedFileRecord) error {
	if len(records) == 0 {
		return errors.New("extracted update archive contained no files")
	}
	for _, rec := range records {
		full := filepath.Join(unpackedDir, filepath.FromSlash(rec.relPath))
		info, err := os.Lstat(full)
		if err != nil {
			return fmt.Errorf("extracted update file %q vanished before install (likely quarantined by antivirus); existing installation preserved: %w", rec.relPath, err)
		}
		if !info.Mode().IsRegular() || info.Size() != rec.size {
			return fmt.Errorf("extracted update file %q changed before install (size %d != %d, likely modified by antivirus); existing installation preserved", rec.relPath, info.Size(), rec.size)
		}
		sum, err := hashFileSHA256(full)
		if err != nil {
			return fmt.Errorf("read extracted update file %q before install (likely locked by antivirus); existing installation preserved: %w", rec.relPath, err)
		}
		if sum != rec.sha256 {
			return fmt.Errorf("extracted update file %q digest mismatch before install (%s != %s); existing installation preserved",
				rec.relPath, hex.EncodeToString(sum[:8]), hex.EncodeToString(rec.sha256[:8]))
		}
	}
	return nil
}

func openFileWithRetry(path string) (*os.File, error) {
	var f *os.File
	err := retryInUse(func() error {
		var oerr error
		f, oerr = os.Open(path)
		return oerr
	})
	return f, err
}

func createFileWithRetry(path string, mode os.FileMode) (*os.File, error) {
	var f *os.File
	err := retryInUse(func() error {
		var oerr error
		f, oerr = os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		return oerr
	})
	return f, err
}

func hashFileSHA256(path string) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	f, err := openFileWithRetry(path)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return zero, err
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// orderSwapEntries orders top-level entries so directories and non-critical
// assets swap first, helper executables next, the primary / running DeskPeer
// executable after those, and deskpeer-service.exe LAST (so a running Windows
// DeskPeerService polling its own binary fingerprint never stops an updating
// DeskPeer.exe --agent before DeskPeer.exe has finished swapping).
func orderSwapEntries(srcDir string, names []string, running string) []string {
	ordered := append([]string(nil), names...)
	tier := func(name string) int {
		if strings.EqualFold(strings.TrimSpace(name), "deskpeer-service.exe") {
			return 3
		}
		if isPrimaryExecutableEntry(name, running) {
			return 2
		}
		if isCoreExecutableEntry(name) || strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".exe") {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(ordered, func(a, b string) int {
		ta, tb := tier(a), tier(b)
		if ta != tb {
			if ta < tb {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	_ = srcDir
	return ordered
}

type swapJournal struct {
	oldDir  string
	suffix  string
	moved   [][2]string // [dst, aside]
	placed  [][2]string // [src, dst]
	placedM map[string]string
	seq     int
}

func newSwapJournal(oldDir, suffix string) *swapJournal {
	return &swapJournal{
		oldDir:  oldDir,
		suffix:  suffix,
		placedM: make(map[string]string),
	}
}

func (j *swapJournal) asidePath(name string) string {
	j.seq++
	base := filepath.Base(name)
	if j.seq == 1 {
		return filepath.Join(j.oldDir, base+j.suffix)
	}
	return filepath.Join(j.oldDir, fmt.Sprintf("%s%s-%d", base, j.suffix, j.seq))
}

func (j *swapJournal) moveAside(dst string) error {
	aside := j.asidePath(dst)
	if err := renameFn(dst, aside); err != nil {
		return err
	}
	j.moved = append(j.moved, [2]string{dst, aside})
	j.placedM[dst] = aside
	return nil
}

func (j *swapJournal) place(src, dst string) error {
	if err := renameFn(src, dst); err != nil {
		return err
	}
	j.placed = append(j.placed, [2]string{src, dst})
	return nil
}

// rollback restores targetDir safely without ever deleting a placed replacement
// unless its original backup was actually restored first (or copied back).
func (j *swapJournal) rollback() {
	restoredDst := make(map[string]bool, len(j.moved))
	for i := len(j.placed) - 1; i >= 0; i-- {
		src, dst := j.placed[i][0], j.placed[i][1]
		aside, hadBackup := j.placedM[dst]
		if !hadBackup {
			if renameFn(dst, src) != nil {
				_ = os.RemoveAll(dst)
			}
			continue
		}
		// Move newly placed entry back to src (staging) before restoring backup;
		// if backup restore fails, put the working new entry back instead of
		// leaving targetDir missing its executable.
		movedNewBack := false
		if renameFn(dst, src) == nil {
			movedNewBack = true
		} else if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			// Placed file already vanished (e.g. AV quarantined it): proceed directly to backup restore.
			movedNewBack = false
		} else {
			// Cannot clear dst cleanly; keep the working placed file rather than deleting it blindly.
			restoredDst[dst] = true
			continue
		}
		if restorePath(aside, dst) == nil {
			restoredDst[dst] = true
		} else if movedNewBack {
			_ = renameFn(src, dst)
			restoredDst[dst] = true
		}
	}
	for i := len(j.moved) - 1; i >= 0; i-- {
		dst, aside := j.moved[i][0], j.moved[i][1]
		if restoredDst[dst] {
			continue
		}
		_ = restorePath(aside, dst)
	}
}

func restorePath(aside, dst string) error {
	if err := renameFn(aside, dst); err == nil {
		return nil
	}
	info, err := os.Lstat(aside)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		return copyFileAtomic(aside, dst, info.Mode())
	}
	return fmt.Errorf("restore %s from %s failed", dst, aside)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := openFileWithRetry(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".restore-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	out, err := createFileWithRetry(tmp, mode|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := renameFn(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// swapDirectoryInPlace merges directory src into an existing directory dst file
// by file. Windows NTFS forbids renaming a directory while any process holds a
// handle inside it (e.g. ffmpeg/ffmpeg.exe or vdd/DeskPeerIddDriver.dll), but
// allows renaming individual running binaries and DLLs aside into oldDir.
func swapDirectoryInPlace(srcDir, dstDir string, j *swapJournal) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	srcEntries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(srcEntries))
	for _, e := range srcEntries {
		name := e.Name()
		seen[entryKey(name)] = true
		srcPath := filepath.Join(srcDir, name)
		dstPath := filepath.Join(dstDir, name)
		srcInfo, serr := os.Lstat(srcPath)
		if serr != nil {
			return serr
		}
		dstInfo, derr := os.Lstat(dstPath)
		if srcInfo.IsDir() {
			if derr == nil && dstInfo.IsDir() {
				if err := swapDirectoryInPlace(srcPath, dstPath, j); err != nil {
					return err
				}
				continue
			}
			if derr == nil {
				if err := j.moveAside(dstPath); err != nil {
					return err
				}
			}
			if err := j.place(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if derr == nil {
			if err := j.moveAside(dstPath); err != nil {
				return err
			}
		}
		if err := j.place(srcPath, dstPath); err != nil {
			return err
		}
	}
	// Best-effort prune obsolete files inside the merged directory.
	if dstEntries, rerr := os.ReadDir(dstDir); rerr == nil {
		for _, e := range dstEntries {
			if seen[entryKey(e.Name())] {
				continue
			}
			_ = j.moveAside(filepath.Join(dstDir, e.Name()))
		}
	}
	return nil
}

func swapDirectoryEntries(srcDir, targetDir, oldDir, runningExe string, extracted []extractedFileRecord) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	var names []string
	ours := make(map[string]bool, len(entries))
	for _, e := range entries {
		name := e.Name()
		if name == mygoFileListName || sameEntryName(name, StagingDirName) {
			continue
		}
		names = append(names, name)
		ours[entryKey(name)] = true
	}
	if len(names) == 0 {
		return errors.New("extracted update is empty")
	}

	suffix := ".old-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	journal := newSwapJournal(oldDir, suffix)

	// Remove entries installed by the previous version (tracked in .mygo-files)
	// that the new archive no longer includes, preserving unmanaged user files,
	// protected core executables, the running executable, and .update-staging.
	running := runningEntryName(targetDir, runningExe)
	var left []string
	for _, name := range readInstalledFileList(targetDir) {
		if ours[entryKey(name)] || sameEntryName(name, running) || isProtectedInstallEntry(name) {
			continue
		}
		dst := filepath.Join(targetDir, name)
		if _, err := os.Lstat(dst); err != nil {
			continue
		}
		if err := journal.moveAside(dst); err != nil {
			left = append(left, name)
		}
	}

	if err := writeInstalledFileList(srcDir, append(append([]string(nil), names...), left...)); err != nil {
		journal.rollback()
		return fmt.Errorf("write %s: %w", mygoFileListName, err)
	}

	ordered := orderSwapEntries(srcDir, names, running)
	for _, name := range append(ordered, mygoFileListName) {
		src := filepath.Join(srcDir, name)
		dst := filepath.Join(targetDir, name)
		srcInfo, serr := os.Lstat(src)
		if serr != nil {
			journal.rollback()
			return fmt.Errorf("staged entry %s missing before swap (likely quarantined by antivirus): %w", name, serr)
		}
		dstInfo, derr := os.Lstat(dst)
		if derr == nil {
			if err := journal.moveAside(dst); err != nil {
				if srcInfo.IsDir() && dstInfo.IsDir() {
					if mergeErr := swapDirectoryInPlace(src, dst, journal); mergeErr != nil {
						journal.rollback()
						return fmt.Errorf("merge locked directory %s: %w", name, mergeErr)
					}
					continue
				}
				journal.rollback()
				return fmt.Errorf("move aside %s: %w", name, err)
			}
		}
		if err := journal.place(src, dst); err != nil {
			journal.rollback()
			return fmt.Errorf("place %s: %w", name, err)
		}
	}

	if hook := testHookAfterPlace; hook != nil {
		hook(targetDir, oldDir)
	}

	// Post-swap verification: confirm every extracted core executable actually
	// survived placement in targetDir (catching instant AV quarantine or tampering)
	// BEFORE removing moved-aside backups in oldDir.
	if err := verifyPlacedCoreExecutables(targetDir, running, extracted); err != nil {
		journal.rollback()
		return err
	}

	for _, m := range journal.moved {
		base := filepath.Base(m[0])
		if keepOldExeBackupsUntilRestart && (isCoreExecutableEntry(base) || isPrimaryExecutableEntry(base, running)) {
			// Keep old executable backup inside .update-staging/old until the
			// updated binary boots and cleans it via CleanStagingLeftoversAsync.
			continue
		}
		_ = os.RemoveAll(m[1])
	}
	return nil
}

func verifyPlacedCoreExecutables(targetDir, running string, extracted []extractedFileRecord) error {
	for _, rec := range extracted {
		if strings.Contains(rec.relPath, "/") {
			continue
		}
		if !isCoreExecutableEntry(rec.relPath) && !isPrimaryExecutableEntry(rec.relPath, running) {
			continue
		}
		full := filepath.Join(targetDir, filepath.FromSlash(rec.relPath))
		info, err := os.Lstat(full)
		if err != nil {
			return fmt.Errorf("updated executable %q vanished immediately after install (likely quarantined by antivirus); restored previous version: %w", rec.relPath, err)
		}
		if !info.Mode().IsRegular() || info.Size() != rec.size {
			return fmt.Errorf("updated executable %q size mismatch after install (%d != %d, likely modified by antivirus); restored previous version", rec.relPath, info.Size(), rec.size)
		}
		sum, err := hashFileSHA256(full)
		if err != nil {
			return fmt.Errorf("updated executable %q unreadable after install (likely quarantined or locked by antivirus); restored previous version: %w", rec.relPath, err)
		}
		if sum != rec.sha256 {
			return fmt.Errorf("updated executable %q digest mismatch after install (%s != %s, likely modified by antivirus); restored previous version",
				rec.relPath, hex.EncodeToString(sum[:8]), hex.EncodeToString(rec.sha256[:8]))
		}
	}
	return nil
}

func isExecutableReadable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return false
	}
	f, err := openFileWithRetry(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func oldCoreBackupOrigName(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	lower := strings.ToLower(trimmed)
	idx := strings.Index(lower, ".old-")
	if idx <= 0 {
		return "", false
	}
	orig := trimmed[:idx]
	if !isCoreExecutableEntry(orig) {
		return "", false
	}
	return orig, true
}

// VerifyOrRecoverExecutable checks before Relaunch that startExe still exists
// and is readable on disk. If antivirus removed or blocked the newly swapped
// executable after install, it restores the newest working backup from
// <installDir>/.update-staging/old.
func VerifyOrRecoverExecutable(installDir, startExe string) (recovered bool, err error) {
	startExe = strings.TrimSpace(startExe)
	if startExe == "" {
		return false, errors.New("executable path is empty")
	}
	if isExecutableReadable(startExe) {
		return false, nil
	}
	base := filepath.Base(startExe)
	if installDir == "" {
		installDir = filepath.Dir(startExe)
	}
	oldDir := filepath.Join(StagingDir(installDir), stagingOldSubdir)
	entries, rerr := os.ReadDir(oldDir)
	if rerr != nil {
		return false, fmt.Errorf("updated executable %q is missing or blocked (likely quarantined by antivirus) and no backup was found in %s", base, oldDir)
	}
	prefix := strings.ToLower(base + ".old-")
	type backupCandidate struct {
		path    string
		name    string
		modTime time.Time
	}
	var candidates []backupCandidate
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(strings.ToLower(e.Name()), prefix) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			continue
		}
		candidates = append(candidates, backupCandidate{
			path:    filepath.Join(oldDir, e.Name()),
			name:    e.Name(),
			modTime: info.ModTime(),
		})
	}
	if len(candidates) == 0 {
		return false, fmt.Errorf("updated executable %q is missing or blocked (likely quarantined by antivirus) and no backup matches %s*", base, base+".old-")
	}
	slices.SortStableFunc(candidates, func(a, b backupCandidate) int {
		if !a.modTime.Equal(b.modTime) {
			if a.modTime.After(b.modTime) {
				return -1
			}
			return 1
		}
		return strings.Compare(b.name, a.name)
	})
	var lastErr error
	for _, cand := range candidates {
		if !isExecutableReadable(cand.path) {
			lastErr = fmt.Errorf("backup %s is unreadable", cand.name)
			continue
		}
		if rerr := restorePath(cand.path, startExe); rerr != nil {
			lastErr = rerr
			continue
		}
		if isExecutableReadable(startExe) {
			return true, nil
		}
		lastErr = fmt.Errorf("restored %s from %s is unreadable", base, cand.name)
	}
	return false, fmt.Errorf("updated executable %q vanished or blocked (likely quarantined by antivirus) and backup restore failed: %w", base, lastErr)
}
