package filetransfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

var (
	ErrClipboardFilesDisabled = errors.New("clipboard file transfers are disabled")
	ErrFileRejectedOrCanceled = errors.New("file transfer was rejected or canceled")
)

const (
	ChunkSize                  = 60 << 10
	MaxChunkFrameSize          = ChunkSize + chunkHeaderSize
	maxBufferedBytes           = 512 << 10
	MaxFileSize                = int64(64) << 30
	MaxClipboardFiles          = 32
	MaxClipboardPasteFiles     = 256
	MaxClipboardBatchBytes     = int64(2 << 30)
	maxActiveTransfers         = 16
	maxPendingClipboardBatches = 16
	maxAuthorizedPasteBatches  = 16
	maxRejectedClipboardIDs    = 256
	PurposeClipboard           = "clipboard"
	PurposeClipboardPaste      = "clipboard_paste"
	ClipboardStagingSubdir     = ".deskpeer-clipboard"

	frameManifest byte = 1
	frameChunk    byte = 2
	frameComplete byte = 3
	frameCancel   byte = 4

	chunkHeaderSize = 1 + 32 + 8
)

type Manifest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256,omitempty"`
	Modified    time.Time `json:"modified,omitempty"`
	Purpose     string    `json:"purpose,omitempty"`
	BatchID     string    `json:"batch_id,omitempty"`
	BatchIndex  int       `json:"batch_index,omitempty"`
	BatchCount  int       `json:"batch_count,omitempty"`
	DestDir     string    `json:"dest_dir,omitempty"`
	RelPath     string    `json:"rel_path,omitempty"`
	TransferID  string    `json:"transfer_id,omitempty"`
	Offset      int64     `json:"offset,omitempty"`
	ResumeKey   string    `json:"resume_key,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
}

type SendOptions struct {
	Purpose         string
	BatchID         string
	BatchIndex      int
	BatchCount      int
	DestDir         string
	RelPath         string
	TransferID      string
	StreamingSHA256 bool
	ResumeOffset    int64
	ResumeKey       string
	Fingerprint     string
	MaxFileSize     int64
	CancelReason    func() string
}

type Complete struct {
	ID          string `json:"id"`
	SHA256      string `json:"sha256,omitempty"`
	RangeSHA256 string `json:"range_sha256,omitempty"`
}

type Cancel struct {
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

type Event struct {
	Type     string
	Path     string
	Manifest Manifest
	Sent     int64
	Total    int64
}

type SendFunc func([]byte) error
type BufferedFunc func() uint64
type ProgressFunc func(event Event)

func EncodeManifest(manifest Manifest) ([]byte, error) {
	payload, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameManifest}, payload...), nil
}

func EncodeComplete(complete Complete) ([]byte, error) {
	payload, err := json.Marshal(complete)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameComplete}, payload...), nil
}

func EncodeCancel(cancel Cancel) ([]byte, error) {
	payload, err := json.Marshal(cancel)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameCancel}, payload...), nil
}

func EncodeChunk(id string, offset int64, payload []byte) ([]byte, error) {
	if len(id) != 32 {
		return nil, errors.New("file id must be 32 hex characters")
	}
	if offset < 0 {
		return nil, errors.New("file offset is negative")
	}
	out := make([]byte, chunkHeaderSize+len(payload))
	out[0] = frameChunk
	copy(out[1:33], id)
	binary.BigEndian.PutUint64(out[33:41], uint64(offset))
	copy(out[41:], payload)
	return out, nil
}

func Decode(data []byte) (Type string, manifest Manifest, complete Complete, cancel Cancel, id string, offset int64, payload []byte, err error) {
	if len(data) == 0 {
		return "", Manifest{}, Complete{}, Cancel{}, "", 0, nil, errors.New("empty file frame")
	}
	switch data[0] {
	case frameManifest:
		Type = "manifest"
		err = json.Unmarshal(data[1:], &manifest)
		id = manifest.ID
	case frameComplete:
		Type = "complete"
		err = json.Unmarshal(data[1:], &complete)
		id = complete.ID
	case frameCancel:
		Type = "cancel"
		err = json.Unmarshal(data[1:], &cancel)
		id = cancel.ID
	case frameChunk:
		Type = "chunk"
		if len(data) < chunkHeaderSize {
			err = errors.New("file chunk is too short")
			return
		}
		id = string(data[1:33])
		offset = int64(binary.BigEndian.Uint64(data[33:41]))
		payload = data[chunkHeaderSize:]
	default:
		err = errors.New("unknown file frame type")
	}
	return
}

func SendFile(ctxDone <-chan struct{}, path string, send SendFunc, buffered BufferedFunc, progress ProgressFunc) (Manifest, error) {
	return SendFileWithOptions(ctxDone, path, send, buffered, progress, SendOptions{})
}

func SendFileWithOptions(ctxDone <-chan struct{}, path string, send SendFunc, buffered BufferedFunc, progress ProgressFunc, options SendOptions) (manifest Manifest, err error) {
	file, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer file.Close()
	return SendOpenedFileWithOptions(ctxDone, file, filepath.Base(path), send, buffered, progress, options)
}

// SendOpenedFileWithOptions streams an already-opened regular *os.File. Callers
// running under Windows LocalSystem impersonation can open+stat the file inside
// WithActiveConsoleUserFS and then stream it outside the impersonated OS thread.
func SendOpenedFileWithOptions(ctxDone <-chan struct{}, file *os.File, displayName string, send SendFunc, buffered BufferedFunc, progress ProgressFunc, options SendOptions) (manifest Manifest, err error) {
	if file == nil {
		return Manifest{}, errors.New("file handle is nil")
	}
	info, err := file.Stat()
	if err != nil {
		return Manifest{}, err
	}
	if !info.Mode().IsRegular() {
		return Manifest{}, errors.New("only regular files can be sent")
	}
	isClipboard := options.Purpose == PurposeClipboard || options.Purpose == PurposeClipboardPaste
	limit := options.MaxFileSize
	if limit <= 0 || limit > MaxFileSize {
		limit = MaxFileSize
	}
	if isClipboard {
		if limit > MaxClipboardBatchBytes {
			limit = MaxClipboardBatchBytes
		}
		if options.StreamingSHA256 || options.ResumeOffset != 0 || strings.TrimSpace(options.ResumeKey) != "" {
			return Manifest{}, errors.New("clipboard transfers do not support streaming or resume")
		}
	}
	if info.Size() > limit {
		return Manifest{}, fmt.Errorf("file exceeds %s limit", formatByteLimit(limit))
	}
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = filepath.Base(file.Name())
	}

	var precomputedSHA string
	var startOffset int64
	var resumeKey string
	var fingerprint string
	if options.StreamingSHA256 {
		if options.ResumeOffset < 0 || options.ResumeOffset > info.Size() {
			return Manifest{}, errors.New("resume offset is outside file size")
		}
		startOffset = options.ResumeOffset
		resumeKey = strings.ToLower(strings.TrimSpace(options.ResumeKey))
		fingerprint = strings.TrimSpace(options.Fingerprint)
		if startOffset > 0 && !IsValidResumeKey(resumeKey) {
			return Manifest{}, errors.New("resumed transfer requires a valid resume key")
		}
		if resumeKey != "" && !IsValidResumeKey(resumeKey) {
			return Manifest{}, errors.New("invalid resume key")
		}
	} else {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return Manifest{}, err
		}
		h := sha256.New()
		hashBuf := make([]byte, ChunkSize)
		hashReader := io.LimitReader(file, info.Size())
		var hashed int64
		for {
			select {
			case <-ctxDone:
				return Manifest{}, errors.New("file transfer canceled")
			default:
			}
			n, readErr := hashReader.Read(hashBuf)
			if n > 0 {
				_, _ = h.Write(hashBuf[:n])
				hashed += int64(n)
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return Manifest{}, readErr
			}
		}
		if hashed != info.Size() {
			return Manifest{}, errors.New("file size changed during hashing")
		}
		precomputedSHA = hex.EncodeToString(h.Sum(nil))
	}

	manifest = Manifest{
		ID: randomID(), Name: name, Size: info.Size(),
		SHA256: precomputedSHA, Modified: info.ModTime().UTC(),
		Purpose: options.Purpose, BatchID: options.BatchID, BatchIndex: options.BatchIndex, BatchCount: options.BatchCount,
		DestDir: strings.TrimSpace(options.DestDir), RelPath: strings.TrimSpace(options.RelPath), TransferID: strings.TrimSpace(options.TransferID),
		Offset: startOffset, ResumeKey: resumeKey, Fingerprint: fingerprint,
	}
	frame, err := EncodeManifest(manifest)
	if err != nil {
		return manifest, err
	}
	if err := send(frame); err != nil {
		return manifest, err
	}
	manifestSent := true
	if progress != nil {
		progress(Event{Type: "start", Manifest: manifest, Sent: startOffset, Total: manifest.Size})
	}
	defer func() {
		if err != nil && manifestSent {
			reason := err.Error()
			if options.CancelReason != nil {
				if custom := strings.TrimSpace(options.CancelReason()); custom != "" {
					reason = custom
				}
			}
			if reason != CancelReasonDisconnect {
				if cancelFrame, cancelErr := EncodeCancel(Cancel{ID: manifest.ID, Reason: reason}); cancelErr == nil {
					_ = send(cancelFrame)
				}
			}
		}
	}()
	if _, err := file.Seek(startOffset, io.SeekStart); err != nil {
		return manifest, err
	}
	buf := make([]byte, ChunkSize)
	chunkReader := io.LimitReader(file, manifest.Size-startOffset)
	var rangeHasher hash.Hash
	if options.StreamingSHA256 {
		rangeHasher = sha256.New()
	}
	offset := startOffset
	for {
		select {
		case <-ctxDone:
			return manifest, errors.New("file transfer canceled")
		default:
		}
		n, readErr := chunkReader.Read(buf)
		if n > 0 {
			frame, err := EncodeChunk(manifest.ID, offset, buf[:n])
			if err != nil {
				return manifest, err
			}
			for buffered != nil && buffered() > maxBufferedBytes {
				select {
				case <-ctxDone:
					return manifest, errors.New("file transfer canceled")
				case <-time.After(10 * time.Millisecond):
				}
			}
			if err := send(frame); err != nil {
				return manifest, err
			}
			if rangeHasher != nil {
				_, _ = rangeHasher.Write(buf[:n])
			}
			offset += int64(n)
			if progress != nil {
				progress(Event{Type: "progress", Manifest: manifest, Sent: offset, Total: manifest.Size})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return manifest, readErr
		}
	}
	if offset != manifest.Size {
		return manifest, errors.New("file size changed during transfer")
	}
	comp := Complete{ID: manifest.ID}
	if rangeHasher != nil {
		digest := hex.EncodeToString(rangeHasher.Sum(nil))
		if startOffset == 0 {
			comp.SHA256 = digest
			manifest.SHA256 = digest
		} else {
			comp.RangeSHA256 = digest
		}
	}
	complete, err := EncodeComplete(comp)
	if err != nil {
		return manifest, err
	}
	if err := send(complete); err != nil {
		return manifest, err
	}
	manifestSent = false
	return manifest, nil
}

type clipboardBatchEntry struct {
	count int
	files map[int]string
}

type ClipboardBatch struct {
	mu      sync.Mutex
	batches map[string]*clipboardBatchEntry
	order   []string
}

func (b *ClipboardBatch) Add(event Event) ([]string, bool) {
	manifest := event.Manifest
	if event.Type != "complete" || manifest.Purpose != PurposeClipboard || manifest.BatchID == "" || manifest.BatchCount <= 0 || manifest.BatchIndex < 0 || manifest.BatchIndex >= manifest.BatchCount || event.Path == "" {
		return nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.batches == nil {
		b.batches = make(map[string]*clipboardBatchEntry)
	}
	entry := b.batches[manifest.BatchID]
	if entry == nil {
		for len(b.batches) >= maxPendingClipboardBatches && len(b.order) > 0 {
			oldest := b.order[0]
			b.order = b.order[1:]
			delete(b.batches, oldest)
		}
		entry = &clipboardBatchEntry{
			count: manifest.BatchCount,
			files: make(map[int]string),
		}
		b.batches[manifest.BatchID] = entry
		b.order = append(b.order, manifest.BatchID)
	} else if entry.count != manifest.BatchCount {
		return nil, false
	}
	entry.files[manifest.BatchIndex] = event.Path
	if len(entry.files) != entry.count {
		return nil, false
	}
	indexes := make([]int, 0, len(entry.files))
	for index := range entry.files {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	paths := make([]string, 0, len(indexes))
	for _, index := range indexes {
		paths = append(paths, entry.files[index])
	}
	delete(b.batches, manifest.BatchID)
	for i, existing := range b.order {
		if existing == manifest.BatchID {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
	return paths, true
}

func SendClipboardBatch(ctxDone <-chan struct{}, paths []string, send SendFunc, buffered BufferedFunc, progress ProgressFunc) error {
	return SendClipboardBatchWithOpener(ctxDone, paths, os.Open, send, buffered, progress)
}

func SendClipboardBatchWithOpener(ctxDone <-chan struct{}, paths []string, openFn func(string) (*os.File, error), send SendFunc, buffered BufferedFunc, progress ProgressFunc) error {
	if len(paths) == 0 {
		return errors.New("clipboard file list is empty")
	}
	if len(paths) > MaxClipboardFiles {
		return errors.New("clipboard has too many files")
	}
	if openFn == nil {
		openFn = os.Open
	}
	opened := make([]*os.File, 0, len(paths))
	closeAll := func() {
		for _, f := range opened {
			if f != nil {
				_ = f.Close()
			}
		}
	}
	defer closeAll()
	var total int64
	for _, path := range paths {
		f, err := openFn(path)
		if err != nil {
			return fmt.Errorf("clipboard file is unavailable: %w", err)
		}
		opened = append(opened, f)
		info, err := f.Stat()
		if err != nil {
			return fmt.Errorf("clipboard file is unavailable: %w", err)
		}
		if !info.Mode().IsRegular() {
			return errors.New("clipboard item must be a regular file")
		}
		if info.Size() > MaxClipboardBatchBytes {
			return errors.New("clipboard file exceeds 2 GiB")
		}
		total += info.Size()
		if total > MaxClipboardBatchBytes {
			return errors.New("clipboard files exceed 2 GiB in total")
		}
	}
	batchID := randomID()
	for index, path := range paths {
		if _, err := SendOpenedFileWithOptions(ctxDone, opened[index], filepath.Base(path), send, buffered, progress, SendOptions{
			Purpose: PurposeClipboard, BatchID: batchID, BatchIndex: index, BatchCount: len(paths),
		}); err != nil {
			return err
		}
	}
	return nil
}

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
	out := make(map[string]struct{}, len(r.activeResumeKeys))
	for k := range r.activeResumeKeys {
		out[k] = struct{}{}
	}
	return out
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
	if err := writeResumeMetaAtomic(state.metaPath, meta); err != nil {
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

func (r *Receiver) Handle(data []byte) (Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Event{}, os.ErrClosed
	}
	kind, manifest, complete, cancel, id, offset, payload, err := Decode(data)
	if err != nil {
		return Event{}, err
	}
	switch kind {
	case "manifest":
		return r.start(manifest)
	case "chunk":
		return r.chunk(id, offset, payload)
	case "complete":
		return r.complete(complete)
	case "cancel":
		return r.cancel(cancel)
	}
	return Event{}, errors.New("unsupported file frame")
}

func (r *Receiver) start(manifest Manifest) (Event, error) {
	if manifest.Purpose == PurposeClipboard && !r.allowClipboardFiles.Load() {
		r.recordRejectedClipboardID(manifest.ID)
		return Event{}, ErrClipboardFilesDisabled
	}
	var pasteStageDir string
	if manifest.Purpose == PurposeClipboardPaste {
		stageDir, authorized := r.authorizedPaste[manifest.BatchID]
		if !authorized || strings.TrimSpace(stageDir) == "" {
			r.recordRejectedClipboardID(manifest.ID)
			return Event{}, ErrClipboardFilesDisabled
		}
		pasteStageDir = stageDir
	}
	if err := validateManifest(manifest); err != nil {
		return Event{}, err
	}
	if _, exists := r.files[manifest.ID]; exists {
		return Event{}, errors.New("file id is already active")
	}
	if len(r.files) >= maxActiveTransfers {
		return Event{}, errors.New("too many concurrent file transfers")
	}
	isClipboard := manifest.Purpose == PurposeClipboard || manifest.Purpose == PurposeClipboardPaste
	if isClipboard {
		var activeClipboardBytes int64
		for _, state := range r.files {
			if state.manifest.Purpose == PurposeClipboard || state.manifest.Purpose == PurposeClipboardPaste {
				activeClipboardBytes += state.manifest.Size
			}
		}
		if activeClipboardBytes+manifest.Size > MaxClipboardBatchBytes {
			return Event{}, errors.New("active incoming clipboard transfers exceed 2 GiB")
		}
		if r.batches == nil {
			r.batches = make(map[string]*receiverBatch)
		}
		batch := r.batches[manifest.BatchID]
		if batch == nil {
			for len(r.batches) >= maxPendingClipboardBatches && len(r.batchOrder) > 0 {
				oldest := r.batchOrder[0]
				r.batchOrder = r.batchOrder[1:]
				delete(r.batches, oldest)
			}
			batch = &receiverBatch{count: manifest.BatchCount}
			r.batches[manifest.BatchID] = batch
			r.batchOrder = append(r.batchOrder, manifest.BatchID)
		} else if batch.count != manifest.BatchCount {
			return Event{}, errors.New("clipboard batch metadata mismatch")
		}
		if batch.bytes+manifest.Size > MaxClipboardBatchBytes {
			return Event{}, errors.New("clipboard batch exceeds 2 GiB")
		}
		batch.bytes += manifest.Size
	}
	name, err := SafeName(manifest.Name)
	if err != nil {
		return Event{}, err
	}
	targetDir := r.baseDir
	fileName := name
	if manifest.Purpose == PurposeClipboardPaste {
		targetDir = pasteStageDir
		if err := ensureSafeDirectoryTarget(targetDir); err != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, err
		}
		if rel := strings.TrimSpace(manifest.RelPath); rel != "" {
			resolvedDir, resolvedName, rerr := prepareRelSubdirs(targetDir, rel)
			if rerr != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, rerr
			}
			targetDir = resolvedDir
			fileName = resolvedName
		}
	} else if manifest.Purpose != PurposeClipboard {
		if r.destResolver != nil {
			resolved, err := r.destResolver(manifest)
			if err != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, err
			}
			if strings.TrimSpace(resolved) != "" {
				cleanDest, vErr := ValidateAbsoluteHostPath(resolved)
				if vErr != nil {
					r.recordRejectedTransferID(manifest.ID)
					return Event{Manifest: manifest}, vErr
				}
				targetDir = cleanDest
			}
		} else if destDir := strings.TrimSpace(manifest.DestDir); destDir != "" && r.allowDestDir.Load() {
			cleanDest, vErr := ValidateAbsoluteHostPath(destDir)
			if vErr != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, vErr
			}
			info, err := os.Stat(cleanDest)
			if err != nil || !info.IsDir() {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, errors.New("destination directory is unavailable")
			}
			targetDir = cleanDest
		}
		if err := ensureSafeDirectoryTarget(targetDir); err != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, err
		}
		if rel := strings.TrimSpace(manifest.RelPath); rel != "" {
			resolvedDir, resolvedName, rerr := prepareRelSubdirs(targetDir, rel)
			if rerr != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, rerr
			}
			targetDir = resolvedDir
			fileName = resolvedName
		}
	}
	if !isClipboard {
		var pendingBytes int64
		for _, state := range r.files {
			if rem := state.manifest.Size - state.received; rem > 0 {
				pendingBytes += rem
			}
		}
		needed := (manifest.Size - manifest.Offset) + pendingBytes
		if err := checkVolumeFreeSpace(r.freeSpaceFn, targetDir, needed); err != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, err
		}
	}

	var (
		temp           *os.File
		tempPath       string
		metaPath       string
		resumeKey      string
		startOffset    int64
		lastCheckpoint int64
	)
	isResumable := !isClipboard && (strings.TrimSpace(manifest.ResumeKey) != "" || strings.TrimSpace(manifest.Fingerprint) != "")
	if isResumable {
		reqKey := strings.ToLower(strings.TrimSpace(manifest.ResumeKey))
		fp := strings.TrimSpace(manifest.Fingerprint)
		if fp != "" {
			canonicalKey := ComputeResumeKey(targetDir, fileName, manifest.Size, fp)
			if reqKey != "" && reqKey != canonicalKey {
				if manifest.Offset > 0 {
					r.recordRejectedTransferID(manifest.ID)
					return Event{Manifest: manifest}, errors.New("resume key does not match target path and fingerprint")
				}
				reqKey = canonicalKey
			} else if reqKey == "" {
				reqKey = canonicalKey
			}
		}
		if !IsValidResumeKey(reqKey) {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, errors.New("invalid resume key")
		}
		if r.activeResumeKeys == nil {
			r.activeResumeKeys = make(map[string]string)
		}
		if _, busy := r.activeResumeKeys[reqKey]; busy {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, ErrResumeConflict
		}
		var perr error
		tempPath, perr = resumePartPath(targetDir, reqKey)
		if perr != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, perr
		}
		metaPath, perr = resumeMetaPath(targetDir, reqKey)
		if perr != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, perr
		}
		if manifest.Offset > 0 {
			partInfo, statErr := os.Lstat(tempPath)
			if statErr != nil || partInfo.Mode()&os.ModeSymlink != 0 || !partInfo.Mode().IsRegular() {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, errors.New("resume partial file is unavailable")
			}
			meta, mErr := readResumeMeta(metaPath)
			if mErr != nil || meta.Version != resumeMetaVersion || !strings.EqualFold(meta.ResumeKey, reqKey) || meta.Size != manifest.Size || meta.Fingerprint != fp || meta.Received < manifest.Offset || partInfo.Size() < manifest.Offset {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, errors.New("resume metadata does not match manifest")
			}
			f, openErr := os.OpenFile(tempPath, os.O_RDWR, 0o600)
			if openErr != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, openErr
			}
			if partInfo.Size() > manifest.Offset {
				if truncErr := f.Truncate(manifest.Offset); truncErr != nil {
					_ = f.Close()
					r.recordRejectedTransferID(manifest.ID)
					return Event{Manifest: manifest}, truncErr
				}
			}
			temp = f
			startOffset = manifest.Offset
			lastCheckpoint = manifest.Offset
		} else {
			if info, statErr := os.Lstat(tempPath); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, errors.New("refusing to overwrite symlink partial file")
			}
			if info, statErr := os.Lstat(metaPath); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, errors.New("refusing to overwrite symlink metadata file")
			}
			f, openErr := os.OpenFile(tempPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
			if openErr != nil {
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, openErr
			}
			temp = f
			initMeta := ResumeMeta{
				Version:     resumeMetaVersion,
				ResumeKey:   reqKey,
				Name:        fileName,
				RelPath:     strings.TrimSpace(manifest.RelPath),
				Size:        manifest.Size,
				Fingerprint: fp,
				Received:    0,
				UpdatedAt:   r.now().UTC().Unix(),
			}
			if mErr := writeResumeMetaAtomic(metaPath, initMeta); mErr != nil {
				_ = temp.Close()
				_ = os.Remove(tempPath)
				r.recordRejectedTransferID(manifest.ID)
				return Event{Manifest: manifest}, mErr
			}
		}
		resumeKey = reqKey
		r.activeResumeKeys[resumeKey] = manifest.ID
	} else {
		var cerr error
		temp, cerr = os.CreateTemp(targetDir, ".deskpeer-*.part")
		if cerr != nil {
			r.recordRejectedTransferID(manifest.ID)
			return Event{Manifest: manifest}, cerr
		}
		tempPath = temp.Name()
	}

	hasher := sha256.New()
	r.files[manifest.ID] = &incoming{
		manifest:       manifest,
		destDir:        targetDir,
		fileName:       fileName,
		tempPath:       tempPath,
		metaPath:       metaPath,
		resumeKey:      resumeKey,
		file:           temp,
		startOffset:    startOffset,
		received:       startOffset,
		lastCheckpoint: lastCheckpoint,
		streamingHash:  strings.TrimSpace(manifest.SHA256) == "",
		hasher:         hasher,
	}
	return Event{Type: "start", Manifest: manifest, Path: filepath.Join(targetDir, fileName), Sent: startOffset, Total: manifest.Size}, nil
}

func (r *Receiver) cleanupIncoming(id string, state *incoming) {
	_ = r.deleteIncomingLocked(id, state)
}

func ensureSafeDirectoryTarget(dir string) error {
	if err := winlock.RejectReparsePointPath(dir); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to write through a symlink directory")
		}
	}
	return nil
}

func (r *Receiver) chunk(id string, offset int64, payload []byte) (Event, error) {
	if _, rejected := r.rejectedClipboard[id]; rejected {
		return Event{}, ErrClipboardFilesDisabled
	}
	if _, rejected := r.rejectedTransfers[id]; rejected {
		return Event{}, ErrFileRejectedOrCanceled
	}
	state, ok := r.files[id]
	if !ok {
		return Event{}, errors.New("unknown file id")
	}
	if offset != state.received || int64(len(payload)) == 0 || state.received+int64(len(payload)) > state.manifest.Size {
		r.cleanupIncoming(id, state)
		return Event{Manifest: state.manifest}, errors.New("file chunk is out of order")
	}
	if _, err := state.file.WriteAt(payload, offset); err != nil {
		r.cleanupIncoming(id, state)
		r.recordRejectedTransferID(id)
		return Event{Manifest: state.manifest}, err
	}
	if _, err := state.hasher.Write(payload); err != nil {
		r.cleanupIncoming(id, state)
		r.recordRejectedTransferID(id)
		return Event{Manifest: state.manifest}, err
	}
	state.received += int64(len(payload))
	if state.resumeKey != "" && state.received-state.lastCheckpoint >= ResumeCheckpointBytes {
		if err := r.checkpointLocked(state); err != nil {
			r.cleanupIncoming(id, state)
			r.recordRejectedTransferID(id)
			return Event{Manifest: state.manifest}, err
		}
	}
	return Event{Type: "progress", Manifest: state.manifest, Sent: state.received, Total: state.manifest.Size}, nil
}

func (r *Receiver) complete(complete Complete) (Event, error) {
	if _, rejected := r.rejectedClipboard[complete.ID]; rejected {
		r.evictRejectedClipboardID(complete.ID)
		return Event{}, ErrClipboardFilesDisabled
	}
	if _, rejected := r.rejectedTransfers[complete.ID]; rejected {
		r.evictRejectedTransferID(complete.ID)
		return Event{}, ErrFileRejectedOrCanceled
	}
	state, ok := r.files[complete.ID]
	if !ok {
		return Event{}, errors.New("unknown file id")
	}
	delete(r.files, complete.ID)
	if state.resumeKey != "" {
		delete(r.activeResumeKeys, state.resumeKey)
	}
	removePartAndMeta := func() {
		if state.tempPath != "" {
			_ = os.Remove(state.tempPath)
		}
		if state.metaPath != "" {
			_ = os.Remove(state.metaPath)
		}
	}
	if state.received != state.manifest.Size {
		_ = state.file.Close()
		removePartAndMeta()
		return Event{Manifest: state.manifest}, errors.New("file is incomplete")
	}
	if state.resumeKey != "" {
		if err := state.file.Sync(); err != nil {
			_ = state.file.Close()
			removePartAndMeta()
			return Event{Manifest: state.manifest}, err
		}
	}
	if err := state.file.Close(); err != nil {
		removePartAndMeta()
		return Event{Manifest: state.manifest}, err
	}
	sum := fmt.Sprintf("%x", state.hasher.Sum(nil))
	if !state.streamingHash {
		if !strings.EqualFold(sum, state.manifest.SHA256) {
			removePartAndMeta()
			return Event{Manifest: state.manifest}, errors.New("file checksum mismatch")
		}
	} else if state.startOffset == 0 {
		expected := strings.TrimSpace(complete.SHA256)
		if !isValidSHA256Hex(expected) || !strings.EqualFold(sum, expected) {
			removePartAndMeta()
			return Event{Manifest: state.manifest}, errors.New("file checksum mismatch")
		}
		state.manifest.SHA256 = expected
	} else {
		expectedRange := strings.TrimSpace(complete.RangeSHA256)
		if !isValidSHA256Hex(expectedRange) || !strings.EqualFold(sum, expectedRange) {
			removePartAndMeta()
			return Event{Manifest: state.manifest}, errors.New("file range checksum mismatch")
		}
	}
	destDir := state.destDir
	if destDir == "" {
		destDir = r.baseDir
	}
	name := state.fileName
	if name == "" {
		var err error
		name, err = SafeName(state.manifest.Name)
		if err != nil {
			removePartAndMeta()
			return Event{Manifest: state.manifest}, err
		}
	}
	dest, err := linkOrRenameUnique(state.tempPath, destDir, name)
	if err != nil {
		removePartAndMeta()
		return Event{Manifest: state.manifest}, err
	}
	if state.metaPath != "" {
		_ = os.Remove(state.metaPath)
	}
	return Event{Type: "complete", Manifest: state.manifest, Path: dest, Sent: state.received, Total: state.manifest.Size}, nil
}

func (r *Receiver) cancel(cancel Cancel) (Event, error) {
	if _, rejected := r.rejectedClipboard[cancel.ID]; rejected {
		r.evictRejectedClipboardID(cancel.ID)
		return Event{}, ErrClipboardFilesDisabled
	}
	if _, rejected := r.rejectedTransfers[cancel.ID]; rejected {
		r.evictRejectedTransferID(cancel.ID)
		return Event{}, ErrFileRejectedOrCanceled
	}
	state, ok := r.files[cancel.ID]
	if !ok {
		return Event{}, nil
	}
	if state.manifest.Purpose == PurposeClipboard || state.manifest.Purpose == PurposeClipboardPaste {
		if batch := r.batches[state.manifest.BatchID]; batch != nil {
			batch.bytes -= state.manifest.Size
			if batch.bytes < 0 {
				batch.bytes = 0
			}
		}
	}
	if strings.TrimSpace(cancel.Reason) == CancelReasonDisconnect && state.resumeKey != "" && state.received > 0 {
		_ = r.checkpointLocked(state)
		if state.file != nil {
			_ = state.file.Close()
		}
		delete(r.files, cancel.ID)
		delete(r.activeResumeKeys, state.resumeKey)
		return Event{Type: "cancel", Manifest: state.manifest}, nil
	}
	_ = r.deleteIncomingLocked(cancel.ID, state)
	return Event{Type: "cancel", Manifest: state.manifest}, nil
}

func validateManifest(manifest Manifest) error {
	if manifest.Purpose != "" && manifest.Purpose != PurposeClipboard && manifest.Purpose != PurposeClipboardPaste {
		return errors.New("unknown file transfer purpose")
	}
	isClipboard := manifest.Purpose == PurposeClipboard || manifest.Purpose == PurposeClipboardPaste
	if manifest.Purpose == PurposeClipboard {
		if len(manifest.BatchID) != 32 || manifest.BatchCount < 1 || manifest.BatchCount > MaxClipboardFiles || manifest.BatchIndex < 0 || manifest.BatchIndex >= manifest.BatchCount {
			return errors.New("clipboard batch metadata is invalid")
		}
		if strings.TrimSpace(manifest.DestDir) != "" || strings.TrimSpace(manifest.RelPath) != "" || strings.TrimSpace(manifest.TransferID) != "" {
			return errors.New("clipboard transfer must not specify custom destination")
		}
	} else if manifest.Purpose == PurposeClipboardPaste {
		if !IsValidHex32(manifest.BatchID) || manifest.BatchCount < 1 || manifest.BatchCount > MaxClipboardPasteFiles || manifest.BatchIndex < 0 || manifest.BatchIndex >= manifest.BatchCount {
			return errors.New("clipboard paste batch metadata is invalid")
		}
		if strings.TrimSpace(manifest.DestDir) != "" || strings.TrimSpace(manifest.TransferID) != "" {
			return errors.New("clipboard paste transfer must not specify custom destination")
		}
	} else if manifest.BatchID != "" || manifest.BatchIndex != 0 || manifest.BatchCount != 0 {
		return errors.New("batch metadata requires clipboard purpose")
	}
	if len(manifest.TransferID) > 64 {
		return errors.New("transfer id is too long")
	}
	if strings.TrimSpace(manifest.RelPath) != "" {
		if _, err := SafeRelPath(manifest.RelPath); err != nil {
			return err
		}
	}
	if len(manifest.ID) != 32 {
		return errors.New("file id must be 32 hex characters")
	}
	if manifest.Size < 0 || manifest.Size > MaxFileSize {
		return errors.New("file size is outside the allowed range")
	}
	if isClipboard {
		if manifest.Size > MaxClipboardBatchBytes {
			return errors.New("clipboard file exceeds 2 GiB")
		}
		if manifest.Offset != 0 || strings.TrimSpace(manifest.ResumeKey) != "" || strings.TrimSpace(manifest.Fingerprint) != "" {
			return errors.New("clipboard transfer must not specify resume metadata")
		}
		if !isValidSHA256Hex(manifest.SHA256) {
			return errors.New("file checksum must be SHA-256 hex")
		}
	} else {
		if manifest.Offset < 0 || manifest.Offset > manifest.Size {
			return errors.New("file resume offset is outside file size")
		}
		if rk := strings.TrimSpace(manifest.ResumeKey); rk != "" && !IsValidResumeKey(rk) {
			return errors.New("invalid resume key")
		}
		if fp := strings.TrimSpace(manifest.Fingerprint); fp != "" && (!strings.HasPrefix(fp, ResumeFingerprintPrefix) || len(fp) != len(ResumeFingerprintPrefix)+64) {
			return errors.New("invalid file fingerprint")
		}
		if manifest.Offset > 0 {
			if strings.TrimSpace(manifest.ResumeKey) == "" || strings.TrimSpace(manifest.Fingerprint) == "" {
				return errors.New("resumed transfer requires resume_key and fingerprint")
			}
			if strings.TrimSpace(manifest.SHA256) != "" {
				return errors.New("resumed transfer must use streaming range checksum")
			}
		} else if strings.TrimSpace(manifest.SHA256) != "" && !isValidSHA256Hex(manifest.SHA256) {
			return errors.New("file checksum must be SHA-256 hex")
		}
	}
	_, err := SafeName(manifest.Name)
	return err
}

// SafeRelPath validates a forward-slash relative path for folder uploads and
// downloads (e.g. "project/src/main.go"). It rejects absolute paths,
// backslashes, traversal segments, drive prefixes, and excessive nesting.
func SafeRelPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") || strings.Contains(rel, `\`) {
		return "", errors.New("invalid relative file path")
	}
	parts := strings.Split(rel, "/")
	if len(parts) == 0 || len(parts) > 16 {
		return "", errors.New("relative path exceeds maximum depth")
	}
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.Contains(part, ":") {
			return "", errors.New("invalid relative path segment")
		}
		safe, err := SafeName(part)
		if err != nil {
			return "", err
		}
		cleaned = append(cleaned, safe)
	}
	return strings.Join(cleaned, "/"), nil
}

func SafeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\\`) {
		return "", errors.New("invalid file name")
	}
	var cleaned strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			cleaned.WriteByte('_')
			continue
		}
		cleaned.WriteRune(r)
	}
	name = strings.TrimRight(cleaned.String(), ". ")
	if name == "" {
		return "", errors.New("invalid file name")
	}
	if len(name) > 200 {
		return "", errors.New("file name is too long")
	}
	upper := strings.ToUpper(name)
	stem, _, _ := strings.Cut(upper, ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM¹", "COM²", "COM³",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT¹", "LPT²", "LPT³":
		return "", errors.New("reserved file name")
	}
	return name, nil
}

func linkOrRenameUnique(tempPath, baseDir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := filepath.Join(baseDir, name)
	for i := 0; i < 10000; i++ {
		if i > 0 {
			candidate = filepath.Join(baseDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		err := os.Link(tempPath, candidate)
		if err == nil {
			_ = os.Remove(tempPath)
			return candidate, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, os.ErrPermission) {
			break
		}
		break
	}
	dest := uniqueDestination(baseDir, name)
	if err := os.Rename(tempPath, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func uniqueDestination(baseDir, name string) string {
	dest := filepath.Join(baseDir, name)
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return dest
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(baseDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(baseDir, fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext))
}

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed")
	}
	return hex.EncodeToString(b[:])
}
