package filetransfer

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/winlock"
)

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
	reason := strings.TrimSpace(cancel.Reason)
	if reason == CancelReasonDisconnect && state.resumeKey != "" && state.received > 0 {
		_ = r.checkpointLocked(state)
		if state.file != nil {
			_ = state.file.Close()
		}
		delete(r.files, cancel.ID)
		delete(r.activeResumeKeys, state.resumeKey)
		return Event{Type: "cancel", Manifest: state.manifest, CancelReason: reason}, nil
	}
	_ = r.deleteIncomingLocked(cancel.ID, state)
	return Event{Type: "cancel", Manifest: state.manifest, CancelReason: reason}, nil
}

