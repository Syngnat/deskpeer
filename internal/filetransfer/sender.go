package filetransfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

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
		var hashErr error
		precomputedSHA, hashErr = hashFilePrefix(ctxDone, file, info.Size())
		if hashErr != nil {
			return Manifest{}, hashErr
		}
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
			if cancelFrame, cancelErr := EncodeCancel(Cancel{ID: manifest.ID, Reason: reason}); cancelErr == nil {
				_ = send(cancelFrame)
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

func hashFilePrefix(ctxDone <-chan struct{}, file *os.File, size int64) (string, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	hashBuf := make([]byte, ChunkSize)
	hashReader := io.LimitReader(file, size)
	var hashed int64
	for {
		select {
		case <-ctxDone:
			return "", errors.New("file transfer canceled")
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
			return "", readErr
		}
	}
	if hashed != size {
		return "", errors.New("file size changed during hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
