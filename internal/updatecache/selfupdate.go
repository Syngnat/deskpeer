package updatecache

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
)

// OfficialUpdatePublicKey is the Ed25519 public key from mygo.json used to verify
// DeskPeer desktop update archives (verified against mygo.json by repoguard).
const OfficialUpdatePublicKey = "WHjMvUlIhFLTJbl4mw8T1xfrPN+Dsn6EEVnc9fMxD2w="

// StagingDirName is the fixed, deterministic subdirectory created inside the
// DeskPeer install directory when staging updates on Windows and Linux.
// Keeping staging inside targetDir with a constant name ensures antivirus
// folder exclusions for the install directory cover every update automatically
// without creating randomized sibling directories outside the install folder.
const StagingDirName = ".update-staging"

const (
	maxSignedManifestBytes = 1 << 20 // 1 MiB
	mygoFileListName       = ".mygo-files"
	stagingArchiveName     = "update.tar.gz"
	stagingAppSubdir       = "app"
	stagingOldSubdir       = "old"
	stagingActiveMarker    = ".in-progress"
	stagingActiveStaleAge  = 15 * time.Minute
)

var (
	targetInstallLocks sync.Map // cleaned targetDir -> *sync.Mutex
	// testHookAfterExtract is an optional test-only observer invoked after
	// archive extraction and before atomic entry swap.
	testHookAfterExtract func(stageDir, unpackedDir string)
)

// SignedManifest matches mygo's update-<os>-<arch>.json manifest format.
type SignedManifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// StagingDir returns the fixed staging directory path inside targetDir.
func StagingDir(targetDir string) string {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return ""
	}
	return filepath.Join(filepath.Clean(targetDir), StagingDirName)
}

// CanWriteInstallDir probes whether targetDir itself is writable so self-update
// can stage inside targetDir/.update-staging and atomically swap entries without
// ever needing write access to targetDir's parent directory.
func CanWriteInstallDir(targetDir string) bool {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return false
	}
	info, err := os.Stat(targetDir)
	if err != nil || !info.IsDir() {
		return false
	}
	probePath := filepath.Join(targetDir, ".deskpeer-write-probe-"+strconv.Itoa(os.Getpid()))
	f, err := os.OpenFile(probePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probePath)
	return true
}

// CheckSignedManifest fetches the platform update manifest through src and returns
// it when its version is strictly newer than currentVersion, or nil when up to date.
func CheckSignedManifest(ctx context.Context, src *ResumableSource, currentVersion string) (*SignedManifest, error) {
	if src == nil {
		return nil, errors.New("update source is required")
	}
	body, err := src.Manifest(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("fetch update manifest: %w", err)
	}
	defer body.Close()

	var m SignedManifest
	if err := json.NewDecoder(io.LimitReader(body, maxSignedManifestBytes)).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode update manifest: %w", err)
	}
	m.Version = buildinfo.NormalizeVersion(m.Version)
	m.URL = strings.TrimSpace(m.URL)
	m.Signature = strings.TrimSpace(m.Signature)
	if m.Version == "" || m.URL == "" || m.Size <= 0 || m.Size > defaultMaxUpdateBytes || m.Signature == "" {
		return nil, errors.New("incomplete update manifest")
	}
	if currentVersion != "" && buildinfo.CompareVersions(m.Version, currentVersion) <= 0 {
		return nil, nil
	}
	return &m, nil
}

// InstallSignedArchive downloads manifest.URL via src, verifies exact byte length
// and Ed25519 signature over its SHA-256 digest using pubKeyB64, extracts the
// tar.gz archive safely into the fixed targetDir/.update-staging/app directory,
// verifies extracted file integrity against antivirus removal, and atomically
// swaps its entries into targetDir.
func InstallSignedArchive(
	ctx context.Context,
	src *ResumableSource,
	manifest *SignedManifest,
	pubKeyB64 string,
	targetDir string,
	onProgress func(downloaded, total int64),
) error {
	runningExe, _ := os.Executable()
	return InstallSignedArchiveWithRunningExe(ctx, src, manifest, pubKeyB64, targetDir, runningExe, onProgress)
}

// InstallSignedArchiveWithRunningExe behaves like InstallSignedArchive while
// accepting the startup executable path explicitly so repeated updates on
// Windows/Linux still recognize the original install binary name even after a
// prior swap moved the running executable aside.
func InstallSignedArchiveWithRunningExe(
	ctx context.Context,
	src *ResumableSource,
	manifest *SignedManifest,
	pubKeyB64 string,
	targetDir string,
	runningExe string,
	onProgress func(downloaded, total int64),
) error {
	if src == nil || manifest == nil {
		return errors.New("update source and manifest are required")
	}
	if manifest.Size <= 0 || manifest.Size > defaultMaxUpdateBytes {
		return fmt.Errorf("invalid archive size %d", manifest.Size)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid Ed25519 update public key")
	}
	pub := ed25519.PublicKey(pubBytes)

	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(manifest.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid update signature encoding")
	}

	targetDir = filepath.Clean(strings.TrimSpace(targetDir))
	if targetDir == "" || targetDir == "." {
		return errors.New("target install directory is required")
	}

	unlock := lockTargetInstallDir(targetDir)
	defer unlock()

	stageDir, unpackedDir, oldDir, err := prepareStagingDir(targetDir)
	if err != nil {
		return fmt.Errorf("prepare staging directory inside install dir: %w", err)
	}
	archivePath := filepath.Join(stageDir, stagingArchiveName)
	defer cleanupAfterInstall(stageDir, archivePath, unpackedDir, oldDir)

	if err := downloadAndVerifySignedArchive(ctx, src, manifest.URL, manifest.Size, pub, sigBytes, archivePath, onProgress); err != nil {
		return err
	}
	extracted, err := extractSignedTarGz(archivePath, unpackedDir)
	if err != nil {
		return fmt.Errorf("extract update archive: %w", err)
	}
	if hook := testHookAfterExtract; hook != nil {
		hook(stageDir, unpackedDir)
	}
	if err := verifyExtractedFiles(unpackedDir, extracted); err != nil {
		return err
	}
	if err := swapDirectoryEntries(unpackedDir, targetDir, oldDir, runningExe, extracted); err != nil {
		return fmt.Errorf("apply update files: %w", err)
	}
	return nil
}

// IsStagingActive reports whether an in-directory self-update is actively
// staging or swapping inside targetDir (indicated by a fresh .in-progress marker).
func IsStagingActive(targetDir string) bool {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return false
	}
	markerPath := filepath.Join(StagingDir(targetDir), stagingActiveMarker)
	info, err := os.Stat(markerPath)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) < stagingActiveStaleAge
}

// CleanStagingLeftovers removes old swapped-aside binaries inside
// targetDir/.update-staging/old and legacy targetDir/.*.old-* files left behind
// while the previous version was still running on Windows. It never removes an
// active in-flight download or unpacked app directory. It returns true when all
// leftover files are gone (or none existed).
func CleanStagingLeftovers(targetDir string) bool {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return true
	}
	targetDir = filepath.Clean(targetDir)
	allClean := true

	// Clean legacy top-level .*.old-* leftovers from earlier MyGo / selfupdate versions.
	if olds, err := filepath.Glob(filepath.Join(targetDir, ".*.old-*")); err == nil {
		for _, p := range olds {
			if err := os.RemoveAll(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				allClean = false
			}
		}
	}

	stageDir := StagingDir(targetDir)
	markerPath := filepath.Join(stageDir, stagingActiveMarker)
	if info, err := os.Stat(markerPath); err == nil {
		if time.Since(info.ModTime()) < stagingActiveStaleAge {
			// Another process is actively staging/swapping an update; do not touch
			// old/ (needed for rollback) or app/.
			return false
		}
		_ = os.Remove(markerPath)
	}
	oldDir := filepath.Join(stageDir, stagingOldSubdir)
	if entries, err := os.ReadDir(oldDir); err == nil {
		for _, e := range entries {
			if origName, isCore := oldCoreBackupOrigName(e.Name()); isCore && isProtectedInstallEntry(origName) {
				livePath := filepath.Join(targetDir, origName)
				if !isExecutableReadable(livePath) {
					// If AV removed a protected core executable (e.g. DeskPeer.exe) before
					// cleanup ran, heal it from backup instead of deleting the only recovery copy.
					_, _ = VerifyOrRecoverExecutable(targetDir, livePath)
					if !isExecutableReadable(livePath) {
						allClean = false
						continue
					}
				}
			}
			p := filepath.Join(oldDir, e.Name())
			if err := os.RemoveAll(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				allClean = false
			}
		}
		_ = os.Remove(oldDir)
	}
	// Only remove stageDir when completely empty so we never interfere with an
	// in-flight update staging update.tar.gz or app/.
	_ = os.Remove(stageDir)
	return allClean
}

// CleanStagingLeftoversAsync cleans update leftovers on startup in the
// background, briefly retrying when the just-exited previous process has not
// finished releasing its executable handle on Windows yet.
func CleanStagingLeftoversAsync(targetDir string) {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return
	}
	go func() {
		if CleanStagingLeftovers(targetDir) {
			return
		}
		for _, delay := range []time.Duration{400 * time.Millisecond, 1200 * time.Millisecond, 3 * time.Second} {
			time.Sleep(delay)
			if CleanStagingLeftovers(targetDir) {
				return
			}
		}
	}()
}

func lockTargetInstallDir(targetDir string) func() {
	key := filepath.Clean(targetDir)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	v, _ := targetInstallLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func prepareStagingDir(targetDir string) (stageDir, unpackedDir, oldDir string, err error) {
	stageDir = StagingDir(targetDir)
	if info, lerr := os.Lstat(stageDir); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			if rerr := os.Remove(stageDir); rerr != nil {
				return "", "", "", rerr
			}
		}
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return "", "", "", err
	}
	markerPath := filepath.Join(stageDir, stagingActiveMarker)
	_ = os.WriteFile(markerPath, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
	archivePath := filepath.Join(stageDir, stagingArchiveName)
	if err := retryInUse(func() error {
		err := os.Remove(archivePath)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}); err != nil {
		return "", "", "", err
	}
	unpackedDir = filepath.Join(stageDir, stagingAppSubdir)
	if err := retryInUse(func() error { return os.RemoveAll(unpackedDir) }); err != nil {
		return "", "", "", err
	}
	if err := os.MkdirAll(unpackedDir, 0o755); err != nil {
		return "", "", "", err
	}
	oldDir = filepath.Join(stageDir, stagingOldSubdir)
	if info, lerr := os.Lstat(oldDir); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = os.Remove(oldDir)
		} else if entries, rerr := os.ReadDir(oldDir); rerr == nil {
			// Best-effort sweep of prior old binaries; still-running binaries stay locked until restart,
			// and backups for any currently missing live core executable are preserved for recovery.
			for _, e := range entries {
				if origName, isCore := oldCoreBackupOrigName(e.Name()); isCore && isProtectedInstallEntry(origName) {
					if !isExecutableReadable(filepath.Join(targetDir, origName)) {
						continue
					}
				}
				_ = os.RemoveAll(filepath.Join(oldDir, e.Name()))
			}
		}
	}
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		return "", "", "", err
	}
	return stageDir, unpackedDir, oldDir, nil
}

func cleanupAfterInstall(stageDir, archivePath, unpackedDir, oldDir string) {
	_ = retryInUse(func() error {
		err := os.Remove(archivePath)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	_ = retryInUse(func() error { return os.RemoveAll(unpackedDir) })
	if entries, err := os.ReadDir(oldDir); err == nil {
		for _, e := range entries {
			if keepOldExeBackupsUntilRestart && isOldCoreBackupName(e.Name()) {
				continue
			}
			_ = os.RemoveAll(filepath.Join(oldDir, e.Name()))
		}
	}
	_ = os.Remove(filepath.Join(stageDir, stagingActiveMarker))
	_ = os.Remove(oldDir)
	_ = os.Remove(stageDir)
}

func isOldCoreBackupName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	idx := strings.Index(lower, ".old-")
	if idx <= 0 {
		return false
	}
	return isCoreExecutableEntry(lower[:idx])
}

func downloadAndVerifySignedArchive(
	ctx context.Context,
	src *ResumableSource,
	rawURL string,
	expectedSize int64,
	pub ed25519.PublicKey,
	sig []byte,
	destPath string,
	onProgress func(downloaded, total int64),
) error {
	body, err := src.Open(ctx, rawURL)
	if err != nil {
		return fmt.Errorf("download update archive: %w", err)
	}
	defer body.Close()

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create staging archive: %w", err)
	}
	hasher := sha256.New()
	var written int64
	lastReport := time.Time{}
	buf := make([]byte, 64<<10)
	limited := io.LimitReader(body, expectedSize+1)
	for {
		n, rerr := limited.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, werr := out.Write(chunk); werr != nil {
				_ = out.Close()
				return fmt.Errorf("write staging archive: %w", werr)
			}
			_, _ = hasher.Write(chunk)
			written += int64(n)
			if onProgress != nil && (lastReport.IsZero() || time.Since(lastReport) >= 150*time.Millisecond) {
				lastReport = time.Now()
				onProgress(written, expectedSize)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = out.Close()
			return fmt.Errorf("read update archive: %w", rerr)
		}
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close staging archive: %w", err)
	}
	if written != expectedSize {
		return fmt.Errorf("archive size mismatch: got %d bytes, want %d", written, expectedSize)
	}
	if onProgress != nil {
		onProgress(written, expectedSize)
	}
	digest := hasher.Sum(nil)
	if !ed25519.Verify(pub, digest, sig) {
		return errors.New("update archive signature verification failed")
	}
	return nil
}

func extractSignedTarGz(archivePath, destDir string) ([]extractedFileRecord, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	cleanRoot := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	var totalExtracted int64
	var records []extractedFileRecord
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		cleanName := path.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		cleanName = strings.TrimPrefix(cleanName, "./")
		if cleanName == "." || cleanName == "" {
			continue
		}
		if strings.HasPrefix(cleanName, "/") || cleanName == ".." || strings.HasPrefix(cleanName, "../") {
			return nil, fmt.Errorf("unsafe archive entry %q", hdr.Name)
		}
		topSeg := cleanName
		if idx := strings.IndexByte(topSeg, '/'); idx >= 0 {
			topSeg = topSeg[:idx]
		}
		if sameEntryName(topSeg, StagingDirName) {
			return nil, fmt.Errorf("reserved staging entry in archive %q", hdr.Name)
		}
		target := filepath.Join(cleanRoot, filepath.FromSlash(cleanName))
		rel, err := filepath.Rel(cleanRoot, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return nil, fmt.Errorf("archive entry escapes target: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
		case tar.TypeReg:
			if hdr.Size < 0 || hdr.Size > defaultMaxUpdateBytes {
				return nil, fmt.Errorf("invalid archive entry size for %q", hdr.Name)
			}
			totalExtracted += hdr.Size
			if totalExtracted > defaultMaxUpdateBytes*2 {
				return nil, errors.New("archive expanded size exceeds safety limit")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o200)
			if err != nil {
				return nil, err
			}
			fileHasher := sha256.New()
			written, copyErr := io.Copy(io.MultiWriter(out, fileHasher), io.LimitReader(tr, hdr.Size))
			if copyErr != nil {
				_ = out.Close()
				return nil, copyErr
			}
			if runtime.GOOS != "windows" {
				_ = out.Chmod(mode)
			}
			if err := out.Close(); err != nil {
				return nil, err
			}
			var sum [sha256.Size]byte
			copy(sum[:], fileHasher.Sum(nil))
			records = append(records, extractedFileRecord{
				relPath: cleanName,
				size:    written,
				sha256:  sum,
			})
		case tar.TypeSymlink:
			link := hdr.Linkname
			if filepath.IsAbs(link) {
				return nil, fmt.Errorf("unsafe absolute symlink %q -> %q", hdr.Name, link)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(link)))
			relLink, err := filepath.Rel(cleanRoot, resolved)
			if err != nil || relLink == ".." || strings.HasPrefix(relLink, ".."+string(os.PathSeparator)) {
				return nil, fmt.Errorf("symlink escapes root: %q -> %q", hdr.Name, link)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			_ = os.Remove(target)
			if err := os.Symlink(link, target); err != nil {
				return nil, err
			}
		default:
			// Ignore PAX headers / metadata entries safely.
			if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader {
				continue
			}
			return nil, fmt.Errorf("unsupported tar entry type %d for %q", hdr.Typeflag, hdr.Name)
		}
	}
	return records, nil
}

func readInstalledFileList(targetDir string) []string {
	raw, err := os.ReadFile(filepath.Join(targetDir, mygoFileListName))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		n := strings.TrimRight(line, "\r\n")
		if validFileListEntry(n) {
			out = append(out, n)
		}
	}
	return out
}

func writeInstalledFileList(dir string, entries []string) error {
	var names []string
	for _, e := range entries {
		if validFileListEntry(e) && !sameEntryName(e, StagingDirName) {
			names = append(names, e)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n)
		b.WriteByte('\n')
	}
	return os.WriteFile(filepath.Join(dir, mygoFileListName), []byte(b.String()), 0o644)
}

func validFileListEntry(name string) bool {
	return name != "" && name != "." && name != ".." && name != mygoFileListName &&
		!strings.ContainsAny(name, "/\\\x00\r\n")
}

func runningEntryName(targetDir, exe string) string {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return ""
	}
	dir := targetDir
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if !sameEntryName(filepath.Clean(filepath.Dir(exe)), filepath.Clean(dir)) {
		return ""
	}
	return filepath.Base(exe)
}

func sameEntryName(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if caseInsensitiveFS {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func retryRename(from, to string) error {
	return retryInUse(func() error { return os.Rename(from, to) })
}

// retryInUse retries transient Windows ERROR_SHARING_VIOLATION (32) and
// ERROR_ACCESS_DENIED (5) errors briefly while antivirus scanners or indexers
// inspect freshly unpacked files.
func retryInUse(fn func() error) error {
	for i := 1; ; i++ {
		err := fn()
		if err == nil || i >= 10 || runtime.GOOS != "windows" ||
			(!errors.Is(err, syscall.Errno(32)) && !errors.Is(err, syscall.Errno(5))) {
			return err
		}
		time.Sleep(time.Duration(i) * 100 * time.Millisecond)
	}
}
