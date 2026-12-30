package filetransfer

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// LegacyMaxFileSize and LegacyMaxFolderTransferBytes are enforced when
	// interoperating with peers that do not advertise FSCapLargeFiles.
	LegacyMaxFileSize            = int64(2) << 30
	LegacyMaxFolderTransferBytes = int64(8) << 30

	// ResumeCheckpointBytes controls how often the receiver fsyncs a resumable
	// .part file and atomically updates its .meta checkpoint.
	ResumeCheckpointBytes = int64(4) << 20

	// ResumeTailVerifyBytes is the overlap window hashed at the resume boundary
	// so the sender can verify the receiver's partial file matches the source.
	ResumeTailVerifyBytes = int64(64) << 10

	// ResumeFreeSpaceHeadroom keeps a safety margin on the destination volume so
	// large incoming transfers never exhaust the OS disk.
	ResumeFreeSpaceHeadroom = int64(128) << 20

	// ResumeTTL is the retention window after which stale .part/.meta files are
	// garbage-collected.
	ResumeTTL = 72 * time.Hour

	// ResumeFingerprintPrefix versions the sampled source-file fingerprint format.
	ResumeFingerprintPrefix = "dp-fp-v1:"

	// CancelReasonDisconnect marks a cancellation frame caused by teardown rather
	// than an explicit user cancel so resumable checkpoints stay intact.
	CancelReasonDisconnect = "disconnect"

	resumeMetaVersion = 1
	resumePartPrefix  = ".deskpeer-resume-"
	resumePartSuffix  = ".part"
	resumeMetaSuffix  = ".meta"
)

var (
	ErrInsufficientDiskSpace = errors.New("insufficient disk space")
	ErrResumeConflict        = errors.New("file resume is already active")
)

// ResumeMeta is the compact atomic sidecar stored alongside a resumable .part
// file so interrupted transfers can recover cleanly after crashes or reconnects.
type ResumeMeta struct {
	Version     int    `json:"version"`
	ResumeKey   string `json:"resume_key"`
	Name        string `json:"name"`
	RelPath     string `json:"rel_path,omitempty"`
	Size        int64  `json:"size"`
	Fingerprint string `json:"fingerprint"`
	Received    int64  `json:"received"`
	TailSHA256  string `json:"tail_sha256,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

// ResumeProbeResult describes the verified resumable checkpoint discovered on
// disk for a target file.
type ResumeProbeResult struct {
	ResumeKey    string
	ResumeOffset int64
	TailSHA256   string
}

// IsValidResumeKey returns true when key is a 32-character hex identifier.
func IsValidResumeKey(key string) bool {
	return IsValidHex32(key)
}

// FastFingerprint computes a fast, cross-platform content fingerprint from a
// file's size and head/mid/tail 64 KiB windows (or the full file when
// size <= 192 KiB). It avoids full multi-GiB pre-hashing before sending begins.
func FastFingerprint(r io.ReadSeeker, size int64) (string, error) {
	if r == nil {
		return "", errors.New("fingerprint reader is nil")
	}
	if size < 0 {
		return "", errors.New("file size is negative")
	}
	h := sha256.New()
	var sizeBuf [8]byte
	binary.BigEndian.PutUint64(sizeBuf[:], uint64(size))
	_, _ = h.Write(sizeBuf[:])

	if size == 0 {
		return ResumeFingerprintPrefix + hex.EncodeToString(h.Sum(nil)), nil
	}
	if size <= 3*ResumeTailVerifyBytes {
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		_, _ = h.Write(buf)
		return ResumeFingerprintPrefix + hex.EncodeToString(h.Sum(nil)), nil
	}

	buf := make([]byte, ResumeTailVerifyBytes)
	offsets := [3]int64{
		0,
		(size - ResumeTailVerifyBytes) / 2,
		size - ResumeTailVerifyBytes,
	}
	for _, off := range offsets {
		if _, err := r.Seek(off, io.SeekStart); err != nil {
			return "", err
		}
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		_, _ = h.Write(buf)
	}
	return ResumeFingerprintPrefix + hex.EncodeToString(h.Sum(nil)), nil
}

// FastFingerprintFile opens path, validates it is a regular file, and returns
// its FastFingerprint and byte size.
func FastFingerprintFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, errors.New("only regular files can be fingerprinted")
	}
	fp, err := FastFingerprint(f, info.Size())
	if err != nil {
		return "", 0, err
	}
	return fp, info.Size(), nil
}

// TailSHA256 computes the SHA-256 hex digest of the trailing window ending at
// endOffset (up to ResumeTailVerifyBytes bytes).
func TailSHA256(r io.ReadSeeker, endOffset int64) (string, error) {
	if r == nil {
		return "", errors.New("tail reader is nil")
	}
	if endOffset < 0 {
		return "", errors.New("tail offset is negative")
	}
	if endOffset == 0 {
		return "", nil
	}
	start := endOffset - ResumeTailVerifyBytes
	if start < 0 {
		start = 0
	}
	length := endOffset - start
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return "", err
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:]), nil
}

// ComputeResumeKey derives a deterministic 32-hex key identifying one target
// file transfer inside targetDir.
func ComputeResumeKey(targetDir, fileName string, size int64, fingerprint string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(canonicalPathKey(targetDir)))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(strings.TrimSpace(fileName)))
	_, _ = h.Write([]byte{0})
	var sizeBuf [8]byte
	binary.BigEndian.PutUint64(sizeBuf[:], uint64(size))
	_, _ = h.Write(sizeBuf[:])
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(strings.TrimSpace(fingerprint)))
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func resumePartPath(dir, resumeKey string) (string, error) {
	if !IsValidResumeKey(resumeKey) {
		return "", errors.New("invalid resume key")
	}
	return filepath.Join(dir, resumePartPrefix+strings.ToLower(resumeKey)+resumePartSuffix), nil
}

func resumeMetaPath(dir, resumeKey string) (string, error) {
	if !IsValidResumeKey(resumeKey) {
		return "", errors.New("invalid resume key")
	}
	return filepath.Join(dir, resumePartPrefix+strings.ToLower(resumeKey)+resumeMetaSuffix), nil
}

func writeResumeMetaAtomic(metaPath string, meta ResumeMeta) error {
	payload, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	dir := filepath.Dir(metaPath)
	tmp, err := os.CreateTemp(dir, ".deskpeer-meta-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, metaPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func readResumeMeta(metaPath string) (ResumeMeta, error) {
	info, err := os.Lstat(metaPath)
	if err != nil {
		return ResumeMeta{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ResumeMeta{}, errors.New("resume metadata is not a regular file")
	}
	if info.Size() <= 0 || info.Size() > 16<<10 {
		return ResumeMeta{}, errors.New("resume metadata size is invalid")
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return ResumeMeta{}, err
	}
	var meta ResumeMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return ResumeMeta{}, err
	}
	return meta, nil
}

func resolveResumeLocation(baseDir, relPath, name string) (targetDir, fileName string, dirExists bool, err error) {
	cleanBase, err := ValidateAbsoluteHostPath(baseDir)
	if err != nil {
		return "", "", false, err
	}
	if err := ensureSafeDirectoryTarget(cleanBase); err != nil {
		return "", "", false, err
	}
	safeFile, err := SafeName(name)
	if err != nil {
		return "", "", false, err
	}
	targetDir = cleanBase
	fileName = safeFile
	if rel := strings.TrimSpace(relPath); rel != "" {
		safeRel, rerr := SafeRelPath(rel)
		if rerr != nil {
			return "", "", false, rerr
		}
		parts := strings.Split(safeRel, "/")
		fileName = parts[len(parts)-1]
		cur := cleanBase
		for _, seg := range parts[:len(parts)-1] {
			cur = filepath.Join(cur, seg)
			info, statErr := os.Lstat(cur)
			if errors.Is(statErr, os.ErrNotExist) {
				// Compute the canonical future directory path without creating it on disk.
				remaining := append([]string{cleanBase}, parts[:len(parts)-1]...)
				return filepath.Join(remaining...), fileName, false, nil
			}
			if statErr != nil {
				return "", "", false, statErr
			}
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return "", "", false, errors.New("refusing to probe through non-directory or symlink segment")
			}
			if err := ensureSafeDirectoryTarget(cur); err != nil {
				return "", "", false, err
			}
		}
		targetDir = cur
	}
	info, statErr := os.Stat(targetDir)
	if errors.Is(statErr, os.ErrNotExist) {
		return targetDir, fileName, false, nil
	}
	if statErr != nil || !info.IsDir() {
		return "", "", false, errors.New("destination directory is unavailable")
	}
	return targetDir, fileName, true, nil
}

// ProbeResume inspects baseDir (and optional relPath subdirectories) for a
// verified resumable .part/.meta pair matching (name, size, fingerprint).
// It truncates dirty crash tails to the last valid offset, removes corrupt
// sidecars, and returns ResumeOffset=0 when no valid partial exists.
//
// Verification boundary (resume_v1): resume validates the 64 KiB overlap window
// ending at ResumeOffset (TailSHA256) plus the resumed suffix RangeSHA256
// covering [ResumeOffset, Size). Silent on-disk bitrot strictly before
// (ResumeOffset - 64 KiB) is intentionally outside resume_v1 scope so 64 GiB
// transfers can resume without re-hashing tens of gigabytes on reconnect.
func ProbeResume(baseDir, relPath, name string, size int64, fingerprint string) (ResumeProbeResult, error) {
	return ProbeResumeWithActiveKeys(baseDir, relPath, name, size, fingerprint, nil)
}

// ProbeResumeWithActiveKeys behaves like ProbeResume, but rejects any computed
// resume key present in activeKeys with ErrResumeConflict before inspecting,
// truncating, or deleting the active .part/.meta files.
func ProbeResumeWithActiveKeys(baseDir, relPath, name string, size int64, fingerprint string, activeKeys map[string]struct{}) (ResumeProbeResult, error) {
	if size < 0 || size > MaxFileSize {
		return ResumeProbeResult{}, errors.New("file size is outside the allowed range")
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if !strings.HasPrefix(fingerprint, ResumeFingerprintPrefix) || len(fingerprint) != len(ResumeFingerprintPrefix)+64 {
		return ResumeProbeResult{}, errors.New("invalid file fingerprint")
	}
	targetDir, fileName, dirExists, err := resolveResumeLocation(baseDir, relPath, name)
	if err != nil {
		return ResumeProbeResult{}, err
	}
	key := ComputeResumeKey(targetDir, fileName, size, fingerprint)
	if _, busy := activeKeys[key]; busy {
		return ResumeProbeResult{}, ErrResumeConflict
	}
	if !dirExists || size == 0 {
		return ResumeProbeResult{ResumeKey: key}, nil
	}
	partPath, err := resumePartPath(targetDir, key)
	if err != nil {
		return ResumeProbeResult{}, err
	}
	metaPath, err := resumeMetaPath(targetDir, key)
	if err != nil {
		return ResumeProbeResult{}, err
	}
	resetPartial := func() ResumeProbeResult {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return ResumeProbeResult{ResumeKey: key}
	}

	partInfo, partErr := os.Lstat(partPath)
	meta, metaErr := readResumeMeta(metaPath)
	if partErr != nil || metaErr != nil {
		if !errors.Is(partErr, os.ErrNotExist) || !errors.Is(metaErr, os.ErrNotExist) {
			return resetPartial(), nil
		}
		return ResumeProbeResult{ResumeKey: key}, nil
	}
	if partInfo.Mode()&os.ModeSymlink != 0 || !partInfo.Mode().IsRegular() {
		return resetPartial(), nil
	}
	if meta.Version != resumeMetaVersion ||
		!strings.EqualFold(meta.ResumeKey, key) ||
		meta.Size != size ||
		meta.Fingerprint != fingerprint ||
		meta.Received <= 0 {
		return resetPartial(), nil
	}

	offset := partInfo.Size()
	if meta.Received < offset {
		offset = meta.Received
	}
	if offset <= 0 {
		return resetPartial(), nil
	}
	// If the partial already reached EOF (e.g. crash before rename), step back
	// one tail window so the sender re-verifies the boundary and completes cleanly.
	steppedBack := false
	if offset >= size {
		if size > ResumeTailVerifyBytes {
			offset = size - ResumeTailVerifyBytes
			steppedBack = true
		} else {
			return resetPartial(), nil
		}
	}

	partFile, err := os.OpenFile(partPath, os.O_RDWR, 0o600)
	if err != nil {
		return resetPartial(), nil
	}
	closePart := func() {
		if partFile != nil {
			_ = partFile.Close()
			partFile = nil
		}
	}
	defer closePart()
	closeAndReset := func() ResumeProbeResult {
		closePart()
		return resetPartial()
	}

	if partInfo.Size() != offset {
		if err := partFile.Truncate(offset); err != nil {
			return closeAndReset(), nil
		}
		_ = partFile.Sync()
	}
	actualTail, err := TailSHA256(partFile, offset)
	if err != nil || actualTail == "" {
		return closeAndReset(), nil
	}
	// When offset matches meta.Received and we did not step back, meta.TailSHA256
	// must match the bytes currently on disk; otherwise treat the partial as corrupt.
	if !steppedBack && offset == meta.Received && meta.TailSHA256 != "" && !strings.EqualFold(actualTail, meta.TailSHA256) {
		return closeAndReset(), nil
	}
	closePart()
	if offset != meta.Received || !strings.EqualFold(actualTail, meta.TailSHA256) {
		meta.Received = offset
		meta.TailSHA256 = actualTail
		meta.UpdatedAt = time.Now().UTC().Unix()
		if err := writeResumeMetaAtomic(metaPath, meta); err != nil {
			return resetPartial(), nil
		}
	}
	return ResumeProbeResult{
		ResumeKey:    key,
		ResumeOffset: offset,
		TailSHA256:   actualTail,
	}, nil
}

const (
	maxSweepDepth = 16
	maxSweepDirs  = 256
)

// SweepStaleResumes deletes resumable .part and .meta files in dir and nested
// non-symlink subdirectories (bounded by depth and directory count) older than
// ttl relative to now, skipping any resume key present in activeKeys.
func SweepStaleResumes(dir string, now time.Time, ttl time.Duration, activeKeys map[string]struct{}) int {
	if strings.TrimSpace(dir) == "" {
		return 0
	}
	if now.IsZero() {
		now = time.Now()
	}
	if ttl <= 0 {
		ttl = ResumeTTL
	}
	visited := 0
	return sweepStaleResumesDir(dir, now, ttl, activeKeys, 0, &visited)
}

func sweepStaleResumesDir(dir string, now time.Time, ttl time.Duration, activeKeys map[string]struct{}, depth int, visited *int) int {
	if depth > maxSweepDepth || *visited >= maxSweepDirs {
		return 0
	}
	if err := ensureSafeDirectoryTarget(dir); err != nil {
		return 0
	}
	*visited++
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	keys := make(map[string]struct{})
	var subdirs []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			if entry.Type()&os.ModeSymlink == 0 && depth < maxSweepDepth && *visited+len(subdirs) < maxSweepDirs {
				subdirs = append(subdirs, filepath.Join(dir, name))
			}
			continue
		}
		if !strings.HasPrefix(name, resumePartPrefix) {
			continue
		}
		rest := strings.TrimPrefix(name, resumePartPrefix)
		var key string
		switch {
		case strings.HasSuffix(rest, resumePartSuffix):
			key = strings.TrimSuffix(rest, resumePartSuffix)
		case strings.HasSuffix(rest, resumeMetaSuffix):
			key = strings.TrimSuffix(rest, resumeMetaSuffix)
		default:
			continue
		}
		if IsValidResumeKey(key) {
			keys[strings.ToLower(key)] = struct{}{}
		}
	}
	removed := 0
	for key := range keys {
		if _, active := activeKeys[key]; active {
			continue
		}
		partPath, _ := resumePartPath(dir, key)
		metaPath, _ := resumeMetaPath(dir, key)
		var latest time.Time
		if meta, err := readResumeMeta(metaPath); err == nil && meta.UpdatedAt > 0 {
			latest = time.Unix(meta.UpdatedAt, 0)
		}
		if info, err := os.Lstat(partPath); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		if info, err := os.Lstat(metaPath); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		if latest.IsZero() || now.Sub(latest) > ttl {
			deletedAny := false
			if err := os.Remove(partPath); err == nil {
				deletedAny = true
			}
			if err := os.Remove(metaPath); err == nil {
				deletedAny = true
			}
			if deletedAny {
				removed++
			}
		}
	}
	for _, sub := range subdirs {
		if *visited >= maxSweepDirs {
			break
		}
		removed += sweepStaleResumesDir(sub, now, ttl, activeKeys, depth+1, visited)
	}
	return removed
}

func formatByteLimit(limit int64) string {
	return FormatFSSize(limit, false)
}

// HasCapability returns true when capName appears in caps.
func HasCapability(caps []string, capName string) bool {
	capName = strings.TrimSpace(capName)
	if capName == "" {
		return false
	}
	for _, c := range caps {
		if strings.EqualFold(strings.TrimSpace(c), capName) {
			return true
		}
	}
	return false
}

// DefaultFSCapabilities returns the capability set advertised by modern Go
// DeskPeer peers in FS hello frames.
func DefaultFSCapabilities() []string {
	return []string{FSCapResumeV1, FSCapStreamingSHA256, FSCapLargeFiles}
}

func isValidSHA256Hex(v string) bool {
	if len(v) != 64 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

func checkVolumeFreeSpace(freeSpaceFn func(string) (int64, error), dir string, needed int64) error {
	if needed <= 0 || freeSpaceFn == nil {
		return nil
	}
	freeBytes, err := freeSpaceFn(dir)
	if err != nil {
		return nil
	}
	required := needed + ResumeFreeSpaceHeadroom
	if required < needed {
		// Overflow guard
		return fmt.Errorf("%w: required size exceeds int64", ErrInsufficientDiskSpace)
	}
	if freeBytes < required {
		return fmt.Errorf("%w: need %s free, only %s available", ErrInsufficientDiskSpace, formatByteLimit(required), formatByteLimit(freeBytes))
	}
	return nil
}
