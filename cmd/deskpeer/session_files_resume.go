package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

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
	t.curFileID = ""
	t.curSent = 0
	t.resumable = false
	if t.direction == "download" {
		// Snapshot prior-run completed counts/bytes so out-of-order file
		// completions on DataChannelFiles before FSMsgDownloadAck arrives on
		// DataChannelFS never double-count the current run's totals.
		t.resumeBaseFiles = t.filesDone
		t.resumeBaseBytes = t.baseSent
		t.sentBytes = t.baseSent
	} else {
		t.baseSent = 0
		t.filesDone = 0
		t.resumeBaseFiles = 0
		t.resumeBaseBytes = 0
	}
}

func (cs *controllerSession) fsRemoteCapsSnapshot() []string {
	if cs == nil {
		return nil
	}
	fm := cs.fileManager()
	if fm == nil {
		return nil
	}
	fm.mu.Lock()
	caps := append([]string(nil), fm.remoteCaps...)
	fm.mu.Unlock()
	return caps
}

func (cs *controllerSession) peerHasFSCap(capName string) bool {
	return filetransfer.HasCapability(cs.fsRemoteCapsSnapshot(), capName)
}

func (fm *sessionFileManager) failAllResumeWaiters() {
	if fm == nil {
		return
	}
	fm.resumeBroker.FailAll()
}

func (fm *sessionFileManager) tryAcquireResumeQuerySlot() bool {
	if fm == nil {
		return false
	}
	fm.mu.Lock()
	if fm.resumeQuerySem == nil {
		fm.resumeQuerySem = make(chan struct{}, 4)
	}
	sem := fm.resumeQuerySem
	fm.mu.Unlock()
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (fm *sessionFileManager) releaseResumeQuerySlot() {
	if fm == nil {
		return
	}
	fm.mu.Lock()
	sem := fm.resumeQuerySem
	fm.mu.Unlock()
	if sem != nil {
		<-sem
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

	rx := cs.fileReceiver()
	if rx == nil {
		_ = cs.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgResumeAck,
			RequestID:  req.RequestID,
			TransferID: req.TransferID,
			OK:         false,
			Error:      "file receiver is closed",
		})
		return
	}
	rx.SweepStaleResumes(localDir, time.Now(), filetransfer.ResumeTTL)
	res, err := rx.ProbeResume(localDir, req.RelPath, req.Name, req.FileSize, req.Fingerprint)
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
	if fm == nil {
		return
	}
	fm.resumeBroker.DeliverAck(msg)
}

func (cs *controllerSession) queryResumeFromAgent(ctxDone <-chan struct{}, transferID, destDir, relPath, name string, size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
	fm := cs.ensureFileManager()
	if fm == nil || !cs.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return filetransfer.ResumeProbeResult{}, nil
	}
	if !fm.fsReady.Load() {
		return filetransfer.ResumeProbeResult{}, filetransfer.ErrResumeProbeTransient
	}
	return fm.resumeBroker.Query(ctxDone, cs.done, filetransfer.FSMessage{
		RequestID:   protocol.NewID(),
		TransferID:  transferID,
		Name:        name,
		RelPath:     relPath,
		DestDir:     destDir,
		FileSize:    size,
		Fingerprint: fingerprint,
	}, cs.sendFSMessage)
}

func (cs *controllerSession) prepareUploadSendOptions(ctxDone <-chan struct{}, task *fileTransferTask, item filetransfer.TransferItem, destDir string) (filetransfer.SendOptions, error) {
	caps := cs.fsRemoteCapsSnapshot()
	baseOpts := filetransfer.SendOptions{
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
	if !filetransfer.HasCapability(caps, filetransfer.FSCapStreamingSHA256) {
		if !filetransfer.HasCapability(caps, filetransfer.FSCapLargeFiles) {
			baseOpts.MaxFileSize = filetransfer.LegacyMaxFileSize
		}
		return baseOpts, nil
	}
	f, err := os.Open(item.LocalPath)
	if err != nil {
		return baseOpts, err
	}
	defer f.Close()
	return filetransfer.PrepareStreamingSendOptions(
		f,
		caps,
		baseOpts,
		func(size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
			return cs.queryResumeFromAgent(ctxDone, task.id, destDir, item.RelPath, filepath.Base(item.LocalPath), size, fingerprint)
		},
	)
}

func (cs *controllerSession) prepareResumeFileTask(id string, showUnavailableToast bool) (*uploadQueueItem, *filetransfer.FSMessage, bool) {
	fm := cs.ensureFileManager()
	if fm == nil || strings.TrimSpace(id) == "" {
		return nil, nil, false
	}
	fm.mu.Lock()
	task := fm.tasksByID[id]
	if task == nil || task.status != "failed" || !task.resumable {
		fm.mu.Unlock()
		return nil, nil, false
	}
	direction := task.direction
	if direction == "upload" {
		if len(task.items) == 0 {
			fm.mu.Unlock()
			return nil, nil, false
		}
		task.resetForResume()
		task.runGen++
		gen := task.runGen
		task.status = "queued"
		task.tone = badgeAccent
		task.detail = tr("Resuming…")
		fm.queueExpanded = true
		fm.mu.Unlock()
		return &uploadQueueItem{taskID: id, gen: gen}, nil, true
	}

	if direction == "download" {
		if !fm.fsReady.Load() || len(task.remotePaths) == 0 || strings.TrimSpace(task.destDir) == "" {
			fm.mu.Unlock()
			if showUnavailableToast && !fm.fsReady.Load() {
				cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
			}
			return nil, nil, false
		}
		paths := append([]string(nil), task.remotePaths...)
		var skipRelPaths []string
		if len(task.completedRelPaths) > 0 {
			skipRelPaths = make([]string, 0, len(task.completedRelPaths))
			for rel := range task.completedRelPaths {
				skipRelPaths = append(skipRelPaths, rel)
			}
			sort.Strings(skipRelPaths)
		}
		localDir := task.destDir
		task.resetForResume()
		task.runGen++
		task.status = "active"
		task.tone = badgeAccent
		task.detail = tr("Resuming…")
		fm.approvedDownloadDirs[id] = localDir
		fm.queueExpanded = true
		fm.mu.Unlock()
		return nil, &filetransfer.FSMessage{
			Type:         filetransfer.FSMsgDownload,
			RequestID:    id,
			TransferID:   id,
			Paths:        paths,
			SkipRelPaths: skipRelPaths,
		}, true
	}

	fm.mu.Unlock()
	return nil, nil, false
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
	upItem, dlMsg, ok := cs.prepareResumeFileTask(id, true)
	if !ok {
		return false
	}
	cs.updateSessionUI(func() {})
	if upItem != nil {
		fm.uploadWorkerOnce.Do(func() {
			go cs.runUploadWorker()
		})
		go func(item uploadQueueItem) {
			select {
			case fm.uploadQueue <- item:
			case <-cs.done:
			}
		}(*upItem)
		return true
	}
	if dlMsg != nil {
		if err := cs.sendFSMessage(*dlMsg); err != nil {
			cs.failResumableFileTask(id, localizeFileTransferError(err))
			return false
		}
		return true
	}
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

	var uploadItems []uploadQueueItem
	var downloadMsgs []filetransfer.FSMessage
	for _, id := range ids {
		upItem, dlMsg, ok := cs.prepareResumeFileTask(id, false)
		if !ok {
			continue
		}
		if upItem != nil {
			uploadItems = append(uploadItems, *upItem)
		} else if dlMsg != nil {
			downloadMsgs = append(downloadMsgs, *dlMsg)
		}
	}
	resumed := len(uploadItems)
	if len(uploadItems) > 0 || len(downloadMsgs) > 0 {
		cs.updateSessionUI(func() {})
	}
	if len(uploadItems) > 0 {
		fm.uploadWorkerOnce.Do(func() {
			go cs.runUploadWorker()
		})
		go func(batch []uploadQueueItem) {
			for _, item := range batch {
				select {
				case fm.uploadQueue <- item:
				case <-cs.done:
					return
				}
			}
		}(uploadItems)
	}
	for _, msg := range downloadMsgs {
		if err := cs.sendFSMessage(msg); err != nil {
			cs.failResumableFileTask(msg.TransferID, localizeFileTransferError(err))
			continue
		}
		resumed++
	}
	return resumed
}

func (cs *controllerSession) failResumableFileTask(taskID, reason string) {
	fm := cs.ensureFileManager()
	if fm == nil || taskID == "" {
		return
	}
	fm.mu.Lock()
	if task := fm.tasksByID[taskID]; task != nil && task.status != "canceled" && task.status != "done" && task.status != "failed" {
		task.runGen++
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

func (cs *controllerSession) failUploadTaskForGen(taskID string, gen uint64, reason string, resumable bool) bool {
	fm := cs.ensureFileManager()
	if fm == nil || taskID == "" {
		return false
	}
	updated := false
	fm.mu.Lock()
	if task := fm.tasksByID[taskID]; task != nil && task.runGen == gen && task.status != "canceled" && task.status != "done" {
		task.status = "failed"
		task.tone = badgeDanger
		task.detail = reason
		task.resumable = resumable && len(task.items) > 0
		updated = true
	}
	fm.mu.Unlock()
	if updated {
		cs.updateSessionUI(func() {})
	}
	return updated
}

func (cs *controllerSession) handleDownloadReceiveError(transferID string, err error) (localizedErr string, alreadyHandled bool) {
	localizedErr = localizeFileTransferError(err)
	transferID = strings.TrimSpace(transferID)
	if cs == nil || transferID == "" {
		return localizedErr, false
	}
	fm := cs.ensureFileManager()
	if fm != nil {
		fm.mu.Lock()
		task := fm.tasksByID[transferID]
		if task != nil && (task.status == "failed" || task.status == "canceled" || task.status == "done") {
			alreadyHandled = true
		}
		fm.mu.Unlock()
	}
	if alreadyHandled {
		return localizedErr, true
	}
	if isRecoverableTransferError(err) {
		cs.failResumableFileTask(transferID, localizedErr)
	} else {
		cs.failFileTask(transferID, localizedErr)
	}
	// Stop the remote Agent sender in ordered FS channel order so it releases
	// sendFilesMu and fsDownloadCancels[transferID] before any subsequent Resume.
	_ = cs.sendFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgCancelTransfer,
		TransferID: transferID,
	})
	return localizedErr, false
}

func isRecoverableDownloadErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "too_many_requests", "resume_conflict", "resume_probe_transient", "insufficient_disk_space":
		return true
	default:
		return false
	}
}

func localizeDownloadAckError(code, msg string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "resume_conflict":
		return tr("Another transfer for this file is already active.")
	case "insufficient_disk_space":
		return tr("Insufficient disk space for file transfer.")
	}
	if strings.TrimSpace(msg) != "" {
		return localizeFileTransferError(errors.New(msg))
	}
	return tr("File transfer failed")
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
		errors.Is(err, filetransfer.ErrResumeProbeTransient) {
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
