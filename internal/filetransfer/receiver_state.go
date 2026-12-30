package filetransfer

import (
	"errors"
	"hash"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

type incoming struct {
	manifest       Manifest
	destDir        string
	fileName       string
	tempPath       string
	metaPath       string
	resumeKey      string
	file           *os.File
	startOffset    int64
	received       int64
	lastCheckpoint int64
	streamingHash  bool
	hasher         hash.Hash
}

type receiverBatch struct {
	count int
	bytes int64
}

type Receiver struct {
	mu                   sync.Mutex
	closed               bool
	baseDir              string
	files                map[string]*incoming
	activeResumeKeys     map[string]string
	batches              map[string]*receiverBatch
	batchOrder           []string
	rejectedClipboard    map[string]struct{}
	rejectedOrder        []string
	rejectedTransfers    map[string]struct{}
	rejectedTransOrder   []string
	authorizedPaste      map[string]string
	authorizedPasteOrder []string
	allowClipboardFiles  atomic.Bool
	allowDestDir         atomic.Bool
	destResolver         func(Manifest) (string, error)
	freeSpaceFn          func(string) (int64, error)
	nowFn                func() time.Time
}

// SetFreeSpaceFunc overrides free-disk-space inspection (for deterministic unit
// tests without filling a real volume). Passing nil restores AvailableDiskSpace.
func (r *Receiver) SetFreeSpaceFunc(fn func(string) (int64, error)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if fn == nil {
		r.freeSpaceFn = AvailableDiskSpace
	} else {
		r.freeSpaceFn = fn
	}
	r.mu.Unlock()
}

// SetNowFunc overrides the wall clock used when writing resume checkpoint
// timestamps (for deterministic tests). Passing nil restores time.Now.
func (r *Receiver) SetNowFunc(fn func() time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if fn == nil {
		r.nowFn = time.Now
	} else {
		r.nowFn = fn
	}
	r.mu.Unlock()
}

// ActiveResumeKeys returns a snapshot of resume keys currently held open by
// in-flight incoming transfers so stale sweeps never delete active partials.
func (r *Receiver) ActiveResumeKeys() map[string]struct{} {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.activeResumeKeysLocked()
}

func (r *Receiver) activeResumeKeysLocked() map[string]struct{} {
	out := make(map[string]struct{}, len(r.activeResumeKeys))
	for k := range r.activeResumeKeys {
		out[k] = struct{}{}
	}
	return out
}

// ProbeResume holds the receiver mutex across active-key inspection and disk
// probing so an incoming manifest cannot race with a resume query to open or
// truncate the same .part/.meta files.
func (r *Receiver) ProbeResume(baseDir, relPath, name string, size int64, fingerprint string) (ResumeProbeResult, error) {
	if r == nil {
		return ProbeResume(baseDir, relPath, name, size, fingerprint)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return ProbeResumeWithActiveKeys(baseDir, relPath, name, size, fingerprint, r.activeResumeKeysLocked())
}

// SweepStaleResumes holds the receiver mutex across active-key inspection and
// stale-partial cleanup so active transfers are never touched mid-start.
func (r *Receiver) SweepStaleResumes(dir string, now time.Time, ttl time.Duration) int {
	if r == nil {
		return SweepStaleResumes(dir, now, ttl, nil)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return SweepStaleResumes(dir, now, ttl, r.activeResumeKeysLocked())
}

func (r *Receiver) now() time.Time {
	if r != nil && r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

// SetAllowDestDir controls whether non-clipboard manifests may specify an
// explicit DestDir on the receiver (used by the host Agent when authorized
// with Files permission). Defaults to false so controllers never trust a
// remote peer to choose arbitrary local save directories.
func (r *Receiver) SetAllowDestDir(allow bool) {
	if r == nil {
		return
	}
	r.allowDestDir.Store(allow)
}

// SetDestResolver registers a callback that chooses the destination directory
// for an incoming non-clipboard manifest (for example mapping TransferID to a
// controller-selected local folder or validating Windows service paths).
func (r *Receiver) SetDestResolver(fn func(Manifest) (string, error)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.destResolver = fn
	r.mu.Unlock()
}

// SetAllowClipboardFiles controls whether PurposeClipboard file batches are
// accepted by the receiver. Receivers default to false (fail-closed) so
// background clipboard-file auto-uploads require explicit opt-in.
func (r *Receiver) SetAllowClipboardFiles(allow bool) {
	if r == nil {
		return
	}
	r.allowClipboardFiles.Store(allow)
}

func NewReceiver(baseDir string) (*Receiver, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("download directory is required")
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, err
	}
	return &Receiver{
		baseDir:          baseDir,
		files:            make(map[string]*incoming),
		activeResumeKeys: make(map[string]string),
		batches:          make(map[string]*receiverBatch),
		freeSpaceFn:      AvailableDiskSpace,
		nowFn:            time.Now,
	}, nil
}

func (r *Receiver) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	errs := r.closeAllLocked(true)
	clear(r.rejectedClipboard)
	r.rejectedOrder = nil
	clear(r.rejectedTransfers)
	r.rejectedTransOrder = nil
	clear(r.authorizedPaste)
	r.authorizedPasteOrder = nil
	return errors.Join(errs...)
}

// CancelAll aborts all currently in-flight incoming files and deletes their
// partial temp files without permanently closing the receiver (used on live
// permission revocation so re-granting Files later still works).
func (r *Receiver) CancelAll() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return errors.Join(r.cancelAllLocked(true)...)
}

// CancelByTransferID aborts all in-flight incoming files belonging to transferID
// and records their file IDs so subsequent pipelined chunks are absorbed cleanly.
func (r *Receiver) CancelByTransferID(transferID string) error {
	transferID = strings.TrimSpace(transferID)
	if r == nil || transferID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var errs []error
	for id, state := range r.files {
		if strings.TrimSpace(state.manifest.TransferID) != transferID {
			continue
		}
		errs = append(errs, r.deleteIncomingLocked(id, state)...)
		r.recordRejectedTransferID(id)
	}
	return errors.Join(errs...)
}

func (r *Receiver) closeAllLocked(preserveResumable bool) []error {
	var errs []error
	for id, state := range r.files {
		if preserveResumable && state.resumeKey != "" && state.received > 0 {
			if err := r.checkpointLocked(state); err != nil {
				errs = append(errs, err)
			}
			if state.file != nil {
				if err := state.file.Close(); err != nil {
					errs = append(errs, err)
				}
			}
			delete(r.files, id)
			delete(r.activeResumeKeys, state.resumeKey)
			continue
		}
		errs = append(errs, r.deleteIncomingLocked(id, state)...)
	}
	clear(r.batches)
	r.batchOrder = nil
	return errs
}

func (r *Receiver) cancelAllLocked(recordRejected bool) []error {
	var errs []error
	for id, state := range r.files {
		errs = append(errs, r.deleteIncomingLocked(id, state)...)
		if recordRejected {
			r.recordRejectedTransferID(id)
		}
	}
	clear(r.batches)
	r.batchOrder = nil
	return errs
}

func (r *Receiver) deleteIncomingLocked(id string, state *incoming) []error {
	var errs []error
	delete(r.files, id)
	if state == nil {
		return nil
	}
	if state.resumeKey != "" {
		delete(r.activeResumeKeys, state.resumeKey)
	}
	if state.file != nil {
		if err := state.file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if state.tempPath != "" || state.metaPath != "" {
		if impErr := winlock.WithActiveConsoleUserFS(func() error {
			if state.tempPath != "" {
				if err := os.Remove(state.tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
			}
			if state.metaPath != "" {
				if err := os.Remove(state.metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
			}
			return nil
		}); impErr != nil {
			errs = append(errs, impErr)
		}
	}
	return errs
}

func (r *Receiver) checkpointLocked(state *incoming) error {
	if state == nil || state.resumeKey == "" || state.file == nil || state.metaPath == "" {
		return nil
	}
	if err := state.file.Sync(); err != nil {
		return err
	}
	tail, err := TailSHA256(state.file, state.received)
	if err != nil {
		return err
	}
	meta := ResumeMeta{
		Version:     resumeMetaVersion,
		ResumeKey:   state.resumeKey,
		Name:        state.fileName,
		RelPath:     strings.TrimSpace(state.manifest.RelPath),
		Size:        state.manifest.Size,
		Fingerprint: strings.TrimSpace(state.manifest.Fingerprint),
		Received:    state.received,
		TailSHA256:  tail,
		UpdatedAt:   r.now().UTC().Unix(),
	}
	if err := winlock.WithActiveConsoleUserFS(func() error {
		if err := ensureSafeDirectoryTarget(filepath.Dir(state.metaPath)); err != nil {
			return err
		}
		return writeResumeMetaAtomic(state.metaPath, meta)
	}); err != nil {
		return err
	}
	state.lastCheckpoint = state.received
	return nil
}

func (r *Receiver) recordRejectedTransferID(id string) {
	if len(id) != 32 {
		return
	}
	if r.rejectedTransfers == nil {
		r.rejectedTransfers = make(map[string]struct{})
	}
	if _, exists := r.rejectedTransfers[id]; exists {
		return
	}
	for len(r.rejectedTransfers) >= maxRejectedClipboardIDs && len(r.rejectedTransOrder) > 0 {
		oldest := r.rejectedTransOrder[0]
		r.rejectedTransOrder = r.rejectedTransOrder[1:]
		delete(r.rejectedTransfers, oldest)
	}
	r.rejectedTransfers[id] = struct{}{}
	r.rejectedTransOrder = append(r.rejectedTransOrder, id)
}

func (r *Receiver) evictRejectedTransferID(id string) {
	if _, exists := r.rejectedTransfers[id]; !exists {
		return
	}
	delete(r.rejectedTransfers, id)
	for i, existing := range r.rejectedTransOrder {
		if existing == id {
			r.rejectedTransOrder = append(r.rejectedTransOrder[:i], r.rejectedTransOrder[i+1:]...)
			break
		}
	}
}

func (r *Receiver) recordRejectedClipboardID(id string) {
	if len(id) != 32 {
		return
	}
	if r.rejectedClipboard == nil {
		r.rejectedClipboard = make(map[string]struct{})
	}
	if _, exists := r.rejectedClipboard[id]; exists {
		return
	}
	for len(r.rejectedClipboard) >= maxRejectedClipboardIDs && len(r.rejectedOrder) > 0 {
		oldest := r.rejectedOrder[0]
		r.rejectedOrder = r.rejectedOrder[1:]
		delete(r.rejectedClipboard, oldest)
	}
	r.rejectedClipboard[id] = struct{}{}
	r.rejectedOrder = append(r.rejectedOrder, id)
}

func (r *Receiver) evictRejectedClipboardID(id string) {
	if _, exists := r.rejectedClipboard[id]; !exists {
		return
	}
	delete(r.rejectedClipboard, id)
	for i, existing := range r.rejectedOrder {
		if existing == id {
			r.rejectedOrder = append(r.rejectedOrder[:i], r.rejectedOrder[i+1:]...)
			break
		}
	}
}
