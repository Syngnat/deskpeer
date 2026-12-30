package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

const controllerResumeQueryTimeout = 5 * time.Second

var errControllerResumeProbeTransient = errors.New("resume probe did not complete")

func (t *fileTransferTask) markDisconnectCancel() {
	if t == nil {
		return
	}
	t.disconnectCanceled.Store(true)
	t.cancel()
}

func (t *fileTransferTask) resetForResume() {
	if t == nil {
		return
	}
	t.disconnectCanceled.Store(false)
	t.cancelCh = make(chan struct{})
	t.cancelOnce = sync.Once{}
	t.ackReceived = false
	t.baseSent = 0
	t.curFileID = ""
	t.curSent = 0
	t.filesDone = 0
	t.resumable = false
}

func (cs *controllerSession) peerHasFSCap(capName string) bool {
	if cs == nil {
		return false
	}
	fm := cs.fileManager()
	if fm == nil {
		return false
	}
	fm.mu.Lock()
	caps := fm.remoteCaps
	fm.mu.Unlock()
	return filetransfer.HasCapability(caps, capName)
}

func (fm *sessionFileManager) failAllResumeWaitersLocked() {
	if fm == nil {
		return
	}
	for reqID, ch := range fm.resumeWaiters {
		close(ch)
		delete(fm.resumeWaiters, reqID)
	}
}

func (cs *controllerSession) flushReceivingTransfersPreservePartials() {
	if cs == nil {
		return
	}
	cs.fileMu.Lock()
	rx := cs.fileRx
	cs.fileRx = nil
	cs.fileMu.Unlock()
	if rx != nil {
		_ = rx.Close()
	}
}

// handleFSResumeQuery answers an Agent's download-direction resume_query.
// Security boundary: NEVER trust req.DestDir from the remote host; resolve
// the local save directory strictly from approvedDownloadDirs[req.TransferID].
func (cs *controllerSession) handleFSResumeQuery(req filetransfer.FSMessage) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	transferID := strings.TrimSpace(req.TransferID)
	fm.mu.Lock()
	localDir := fm.approvedDownloadDirs[transferID]
	fm.mu.Unlock()
	if transferID == "" || strings.TrimSpace(localDir) == "" {
		_ = cs.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgResumeAck,
			RequestID:  req.RequestID,
			TransferID: req.TransferID,
			OK:         false,
			Error:      "download transfer is not authorized",
		})
		return
	}

	var activeKeys map[string]struct{}
	cs.fileMu.Lock()
	if cs.fileRx != nil {
		activeKeys = cs.fileRx.ActiveResumeKeys()
	}
	cs.fileMu.Unlock()
	filetransfer.SweepStaleResumes(localDir, time.Now(), filetransfer.ResumeTTL, activeKeys)

	res, err := filetransfer.ProbeResumeWithActiveKeys(localDir, req.RelPath, req.Name, req.FileSize, req.Fingerprint, activeKeys)
	if err != nil {
		errCode := ""
		if errors.Is(err, filetransfer.ErrResumeConflict) {
			errCode = "resume_conflict"
		}
		_ = cs.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgResumeAck,
			RequestID:  req.RequestID,
			TransferID: req.TransferID,
			OK:         false,
			Error:      err.Error(),
			ErrorCode:  errCode,
		})
		return
	}
	_ = cs.sendFSMessage(filetransfer.FSMessage{
		Type:         filetransfer.FSMsgResumeAck,
		RequestID:    req.RequestID,
		TransferID:   req.TransferID,
		OK:           true,
		ResumeKey:    res.ResumeKey,
		ResumeOffset: res.ResumeOffset,
		TailSHA256:   res.TailSHA256,
	})
}

func (cs *controllerSession) handleFSResumeAck(msg filetransfer.FSMessage) {
	fm := cs.fileManager()
	if fm == nil || strings.TrimSpace(msg.RequestID) == "" {
		return
	}
	fm.mu.Lock()
	ch, ok := fm.resumeWaiters[msg.RequestID]
	if ok {
		delete(fm.resumeWaiters, msg.RequestID)
	}
	fm.mu.Unlock()
	if ok {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (cs *controllerSession) queryResumeFromAgent(ctxDone <-chan struct{}, transferID, destDir, relPath, name string, size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
	fm := cs.ensureFileManager()
	if fm == nil || !cs.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return filetransfer.ResumeProbeResult{}, nil
	}
	if !fm.fsReady.Load() {
		return filetransfer.ResumeProbeResult{}, errControllerResumeProbeTransient
	}
	reqID := protocol.NewID()
	ch := make(chan filetransfer.FSMessage, 1)
	fm.mu.Lock()
	if fm.resumeWaiters == nil {
		fm.resumeWaiters = make(map[string]chan filetransfer.FSMessage)
	}
	fm.resumeWaiters[reqID] = ch
	fm.mu.Unlock()

	cleanup := func() {
		fm.mu.Lock()
		delete(fm.resumeWaiters, reqID)
		fm.mu.Unlock()
	}

	if err := cs.sendFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   reqID,
		TransferID:  transferID,
		Name:        name,
		RelPath:     relPath,
		DestDir:     destDir,
		FileSize:    size,
		Fingerprint: fingerprint,
	}); err != nil {
		cleanup()
		return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: %v", errControllerResumeProbeTransient, err)
	}

	timer := time.NewTimer(controllerResumeQueryTimeout)
	defer timer.Stop()
	select {
	case ack, ok := <-ch:
		if !ok {
			return filetransfer.ResumeProbeResult{}, errControllerResumeProbeTransient
		}
		if !ack.OK {
			if strings.EqualFold(strings.TrimSpace(ack.ErrorCode), "resume_conflict") {
				return filetransfer.ResumeProbeResult{}, filetransfer.ErrResumeConflict
			}
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = ack.ErrorCode
			}
			return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: %s", errControllerResumeProbeTransient, msg)
		}
		if !filetransfer.IsValidResumeKey(ack.ResumeKey) {
			return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: invalid resume key", errControllerResumeProbeTransient)
		}
		return filetransfer.ResumeProbeResult{
			ResumeKey:    ack.ResumeKey,
			ResumeOffset: ack.ResumeOffset,
			TailSHA256:   ack.TailSHA256,
		}, nil
	case <-ctxDone:
		cleanup()
		return filetransfer.ResumeProbeResult{}, errControllerResumeProbeTransient
	case <-cs.done:
		cleanup()
		return filetransfer.ResumeProbeResult{}, errControllerResumeProbeTransient
	case <-timer.C:
		cleanup()
		return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: timeout", errControllerResumeProbeTransient)
	}
}

func (cs *controllerSession) prepareUploadSendOptions(ctxDone <-chan struct{}, task *fileTransferTask, item filetransfer.TransferItem, destDir string) (filetransfer.SendOptions, error) {
	opts := filetransfer.SendOptions{
		DestDir:    destDir,
		RelPath:    item.RelPath,
		TransferID: task.id,
		CancelReason: func() string {
			if task != nil && task.disconnectCanceled.Load() {
				return filetransfer.CancelReasonDisconnect
			}
			if !cs.filesAvailable() {
				return filetransfer.CancelReasonDisconnect
			}
			select {
			case <-cs.done:
				return filetransfer.CancelReasonDisconnect
			default:
			}
			return ""
		},
	}
	if !cs.peerHasFSCap(filetransfer.FSCapLargeFiles) {
		opts.MaxFileSize = filetransfer.LegacyMaxFileSize
	}
	if !cs.peerHasFSCap(filetransfer.FSCapStreamingSHA256) {
		return opts, nil
	}
	f, err := os.Open(item.LocalPath)
	if err != nil {
		return opts, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return opts, err
	}
	opts.StreamingSHA256 = true
	fp, fpErr := filetransfer.FastFingerprint(f, info.Size())
	if fpErr != nil {
		return opts, fpErr
	}
	opts.Fingerprint = fp
	if info.Size() == 0 || !cs.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return opts, nil
	}
	probe, probeErr := cs.queryResumeFromAgent(ctxDone, task.id, destDir, item.RelPath, filepath.Base(item.LocalPath), info.Size(), fp)
	if probeErr != nil {
		return opts, probeErr
	}
	opts.ResumeKey = probe.ResumeKey
	if probe.ResumeOffset > 0 && probe.ResumeOffset < info.Size() && probe.TailSHA256 != "" {
		if srcTail, terr := filetransfer.TailSHA256(f, probe.ResumeOffset); terr == nil && strings.EqualFold(srcTail, probe.TailSHA256) {
			opts.ResumeOffset = probe.ResumeOffset
		}
	}
	return opts, nil
}

func (cs *controllerSession) resumeFileTask(id string) bool {
	if cs == nil || strings.TrimSpace(id) == "" {
		return false
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return false
	}
	if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return false
	}

	fm.mu.Lock()
	task := fm.tasksByID[id]
	if task == nil || task.status != "failed" || !task.resumable {
		fm.mu.Unlock()
		return false
	}
	direction := task.direction
	if direction == "upload" {
		if len(task.items) == 0 {
			fm.mu.Unlock()
			return false
		}
		task.resetForResume()
		task.runGen++
		gen := task.runGen
		task.status = "queued"
		task.tone = badgeAccent
		task.detail = tr("Resuming…")
		fm.queueExpanded = true
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})

		fm.uploadWorkerOnce.Do(func() {
			go cs.runUploadWorker()
		})
		go func() {
			select {
			case fm.uploadQueue <- uploadQueueItem{taskID: id, gen: gen}:
			case <-cs.done:
			}
		}()
		return true
	}

	if direction == "download" {
		if !fm.fsReady.Load() || len(task.remotePaths) == 0 || strings.TrimSpace(task.destDir) == "" {
			fm.mu.Unlock()
			if !fm.fsReady.Load() {
				cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
			}
			return false
		}
		paths := append([]string(nil), task.remotePaths...)
		localDir := task.destDir
		task.resetForResume()
		task.status = "active"
		task.tone = badgeAccent
		task.detail = tr("Resuming…")
		fm.approvedDownloadDirs[id] = localDir
		fm.queueExpanded = true
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})

		if err := cs.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownload,
			RequestID:  id,
			TransferID: id,
			Paths:      paths,
		}); err != nil {
			cs.failResumableFileTask(id, err.Error())
			return false
		}
		return true
	}

	fm.mu.Unlock()
	return false
}

func (cs *controllerSession) resumeAllFileTasks() int {
	if cs == nil {
		return 0
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return 0
	}
	if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return 0
	}
	fm.mu.Lock()
	var ids []string
	for _, t := range fm.tasks {
		if t.status == "failed" && t.resumable {
			ids = append(ids, t.id)
		}
	}
	fm.mu.Unlock()

	resumed := 0
	for _, id := range ids {
		if cs.resumeFileTask(id) {
			resumed++
		}
	}
	return resumed
}

func (cs *controllerSession) failResumableFileTask(taskID, reason string) {
	fm := cs.ensureFileManager()
	if fm == nil || taskID == "" {
		return
	}
	fm.mu.Lock()
	if task := fm.tasksByID[taskID]; task != nil && task.status != "canceled" && task.status != "done" {
		task.status = "failed"
		task.tone = badgeDanger
		task.detail = reason
		task.resumable = (task.direction == "upload" && len(task.items) > 0) ||
			(task.direction == "download" && len(task.remotePaths) > 0 && strings.TrimSpace(task.destDir) != "")
	}
	delete(fm.approvedDownloadDirs, taskID)
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func isRecoverableTransferError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, filetransfer.ErrFileRejectedOrCanceled) ||
		errors.Is(err, filetransfer.ErrClipboardFilesDisabled) ||
		errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, os.ErrPermission) ||
		errors.Is(err, errors.ErrUnsupported) {
		return false
	}
	if errors.Is(err, filetransfer.ErrInsufficientDiskSpace) ||
		errors.Is(err, filetransfer.ErrResumeConflict) ||
		errors.Is(err, errControllerResumeProbeTransient) {
		return true
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "exceeds") ||
		strings.Contains(lower, "invalid file") ||
		strings.Contains(lower, "outside") ||
		strings.Contains(lower, "path traversal") ||
		strings.Contains(lower, "symlink") {
		return false
	}
	return true
}
