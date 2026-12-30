package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) toggleFileTransferQueue() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	fm.queueExpanded = !fm.queueExpanded
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) clearCompletedFileTasks() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	kept := make([]*fileTransferTask, 0, len(fm.tasks))
	for _, t := range fm.tasks {
		if t.status == "active" || t.status == "queued" {
			kept = append(kept, t)
		} else {
			delete(fm.tasksByID, t.id)
			delete(fm.approvedDownloadDirs, t.id)
		}
	}
	fm.tasks = kept
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) cancelReceivingTransfer(transferID string) {
	if cs == nil {
		return
	}
	cs.fileMu.Lock()
	rx := cs.fileRx
	cs.fileMu.Unlock()
	if rx == nil {
		return
	}
	if strings.TrimSpace(transferID) == "" {
		rx.CancelAll()
		return
	}
	rx.CancelByTransferID(transferID)
}

func (cs *controllerSession) handleFilesChannelClosed() {
	if cs == nil {
		return
	}
	cs.filesReadyAtomic.Store(false)
	cs.mu.Lock()
	cs.filesReady = false
	fm := cs.fileMgr
	cs.mu.Unlock()
	cs.flushReceivingTransfersPreservePartials()
	if fm != nil {
		fm.failAllResumeWaiters()
		fm.mu.Lock()
		for _, t := range fm.tasks {
			if t.status == "active" || t.status == "queued" {
				t.runGen++
				t.status = "failed"
				t.tone = badgeDanger
				t.detail = tr("File transfer channel disconnected")
				t.resumable = (t.direction == "upload" && len(t.items) > 0) ||
					(t.direction == "download" && len(t.remotePaths) > 0 && strings.TrimSpace(t.destDir) != "")
				t.markDisconnectCancel()
				delete(fm.approvedDownloadDirs, t.id)
			}
		}
		clear(fm.approvedDownloadDirs)
		fm.mu.Unlock()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleFilesPermissionRevoked() {
	if cs == nil {
		return
	}
	cs.cancelReceivingTransfer("")
	cs.mu.Lock()
	fm := cs.fileMgr
	cs.mu.Unlock()
	if fm == nil {
		return
	}
	fm.failAllResumeWaiters()
	fm.mu.Lock()
	for _, t := range fm.tasks {
		t.resumable = false
		if t.status == "active" || t.status == "queued" {
			t.runGen++
			t.status = "canceled"
			t.tone = badgeNeutral
			t.detail = tr("File transfer is disabled on the remote device.")
			t.cancel()
			delete(fm.approvedDownloadDirs, t.id)
		}
	}
	clear(fm.approvedDownloadDirs)
	if fm.modal.side == "remote" {
		fm.modal = fileManagerModal{}
	}
	fm.mu.Unlock()
	if !fm.standalone.Load() {
		fm.open.Store(false)
	}
}

func (cs *controllerSession) cancelFileTask(id string) {
	fm := cs.ensureFileManager()
	if fm == nil || id == "" {
		return
	}
	fm.mu.Lock()
	task := fm.tasksByID[id]
	if task == nil || (task.status != "active" && task.status != "queued") {
		fm.mu.Unlock()
		return
	}
	dir := task.direction
	task.runGen++
	task.status = "canceled"
	task.resumable = false
	task.detail = tr("Canceled")
	task.tone = badgeNeutral
	task.cancel()
	delete(fm.approvedDownloadDirs, id)
	fm.mu.Unlock()

	if dir == "download" {
		cs.cancelReceivingTransfer(id)
		_ = cs.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgCancelTransfer,
			TransferID: id,
		})
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) startUploadSelectedFiles() {
	if cs == nil || !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		if cs != nil {
			cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		}
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	selected := selectedEntriesInOrder(&fm.local)
	remoteDir := fm.remote.currentPath
	fm.mu.Unlock()

	if len(selected) == 0 {
		cs.showSessionToast(tr("Select local files or folders to upload first"), badgeAccent)
		return
	}
	if remoteDir == "" {
		fm.mu.Lock()
		remoteDir = fm.remote.downloadDir
		if remoteDir == "" {
			remoteDir = fm.remote.homeDir
		}
		fm.mu.Unlock()
		if remoteDir == "" {
			cs.showSessionToast(tr("Enter a remote folder before uploading"), badgeAccent)
			return
		}
	}

	paths := make([]string, len(selected))
	for i, e := range selected {
		paths[i] = e.Path
	}
	cs.startUploadPathsToRemote(paths, remoteDir)
}

func (cs *controllerSession) runUploadWorker() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	for {
		select {
		case <-cs.done:
			return
		case qItem := <-fm.uploadQueue:
			cs.executeUploadTask(qItem)
		}
	}
}

func (cs *controllerSession) executeUploadTask(qItem uploadQueueItem) {
	taskID := qItem.taskID
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	task := fm.tasksByID[taskID]
	if task == nil || task.status != "queued" || task.runGen != qItem.gen || task.cancelCh == nil {
		fm.mu.Unlock()
		return
	}
	select {
	case <-task.cancelCh:
		fm.mu.Unlock()
		return
	default:
	}
	task.status = "active"
	task.detail = tr("Preparing upload…")
	items := append([]filetransfer.TransferItem(nil), task.items...)
	emptyDirs := append([]string(nil), task.emptyDirs...)
	destDir := task.destDir
	totalBytes := task.totalBytes
	cancelCh := task.cancelCh
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})

	combinedDone := make(chan struct{})
	taskDone := make(chan struct{})
	defer close(taskDone)
	go func() {
		select {
		case <-cs.done:
		case <-cancelCh:
		case <-taskDone:
		}
		close(combinedDone)
	}()

	// Create any empty folders recursively on the remote side first,
	// deduplicating shared ancestor paths in parent-first depth order.
	if len(emptyDirs) > 0 {
		sep := "/"
		fm.mu.Lock()
		if fm.remote.separator != "" {
			sep = fm.remote.separator
		}
		fm.mu.Unlock()
		type mkdirStep struct {
			depth  int
			parent string
			name   string
			full   string
		}
		seenSteps := make(map[string]struct{})
		var steps []mkdirStep
		for _, relDir := range emptyDirs {
			parts := strings.Split(relDir, "/")
			parent := destDir
			for depth, seg := range parts {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				full := parent + sep + seg
				if strings.HasSuffix(parent, sep) {
					full = parent + seg
				}
				if _, dup := seenSteps[full]; !dup {
					seenSteps[full] = struct{}{}
					steps = append(steps, mkdirStep{depth: depth, parent: parent, name: seg, full: full})
				}
				parent = full
			}
		}
		sort.SliceStable(steps, func(i, j int) bool {
			return steps[i].depth < steps[j].depth
		})
		for _, st := range steps {
			select {
			case <-combinedDone:
				return
			default:
			}
			reqID := protocol.NewID()
			fm.mu.Lock()
			if fm.internalMkdirReqs == nil {
				fm.internalMkdirReqs = make(map[string]struct{})
			}
			fm.internalMkdirReqs[reqID] = struct{}{}
			fm.mu.Unlock()
			if err := cs.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgMkdir,
				RequestID: reqID,
				Path:      st.parent,
				Name:      st.name,
			}); err != nil {
				fm.mu.Lock()
				delete(fm.internalMkdirReqs, reqID)
				fm.mu.Unlock()
				if task.disconnectCanceled.Load() {
					return
				}
				cs.failUploadTaskForGen(taskID, qItem.gen, localizeFileTransferError(err), isRecoverableTransferError(err))
				return
			}
		}
	}

	cs.sendFilesMu.Lock()
	defer cs.sendFilesMu.Unlock()

	var baseSent int64
	completedCount := 0
	for idx, item := range items {
		fm.mu.Lock()
		alreadyDone := task.completedRelPaths != nil && task.completedRelPaths[item.RelPath]
		fm.mu.Unlock()
		if alreadyDone {
			baseSent += item.Size
			completedCount++
			continue
		}
		select {
		case <-combinedDone:
			return
		default:
		}
		if !cs.filesAvailable() {
			if !task.disconnectCanceled.Load() {
				cs.failUploadTaskForGen(taskID, qItem.gen, tr("File transfer channel disconnected"), true)
			}
			return
		}
		sendOpts, probeErr := cs.prepareUploadSendOptions(combinedDone, task, item, destDir)
		if probeErr != nil {
			if task.disconnectCanceled.Load() {
				return
			}
			select {
			case <-cancelCh:
				return
			default:
			}
			msg := localizeFileTransferError(probeErr)
			cs.failUploadTaskForGen(taskID, qItem.gen, msg, isRecoverableTransferError(probeErr))
			return
		}
		_, err := filetransfer.SendFileWithOptions(
			combinedDone,
			item.LocalPath,
			cs.channels.Files.Send,
			cs.channels.Files.BufferedAmount,
			func(ev filetransfer.Event) {
				isStart := ev.Type == "start"
				if isStart || cs.shouldEmitFileTransferProgressUI(baseSent+ev.Sent, totalBytes, false) {
					curSent := baseSent + ev.Sent
					detail := formatTransferProgress(curSent, totalBytes)
					if len(items) > 1 {
						detail = fmt.Sprintf("(%d/%d) %s", idx+1, len(items), detail)
					}
					fm.mu.Lock()
					if t := fm.tasksByID[taskID]; t != nil && t.status == "active" && t.runGen == qItem.gen {
						t.sentBytes = curSent
						t.detail = detail
					}
					fm.mu.Unlock()
					if !cs.isFileManagerOpen() {
						cs.updateFileTransfer("send", ev.Manifest.ID, task.name, detail, curSent, totalBytes, true, badgeAccent, 0)
					} else {
						cs.updateSessionUI(func() {})
					}
				}
			},
			sendOpts,
		)
		if err != nil {
			if task.disconnectCanceled.Load() {
				return
			}
			select {
			case <-cancelCh:
				return
			default:
			}
			log.Printf("session %s upload failed (%s): %v", cs.id, item.LocalPath, err)
			msg := localizeFileTransferError(err)
			if cs.failUploadTaskForGen(taskID, qItem.gen, msg, isRecoverableTransferError(err)) && !cs.isFileManagerOpen() {
				cs.updateFileTransfer("send", taskID, task.name, msg, 0, 0, false, badgeDanger, 0)
			}
			return
		}
		baseSent += item.Size
		completedCount++
		fm.mu.Lock()
		if t := fm.tasksByID[taskID]; t != nil && t.status == "active" && t.runGen == qItem.gen {
			if t.completedRelPaths == nil {
				t.completedRelPaths = make(map[string]bool)
			}
			t.completedRelPaths[item.RelPath] = true
			t.filesDone = completedCount
			t.sentBytes = baseSent
		}
		fm.mu.Unlock()
	}

	fm.mu.Lock()
	refreshRemote := ""
	taskName := ""
	completed := false
	if t := fm.tasksByID[taskID]; t != nil && t.status == "active" && t.runGen == qItem.gen {
		completed = true
		taskName = t.name
		t.status = "done"
		t.sentBytes = t.totalBytes
		t.tone = badgeSuccess
		if destDir != "" {
			t.detail = fmt.Sprintf(tr("Uploaded to %s"), destDir)
		} else {
			t.detail = tr("Saved on remote device")
		}
	}
	if destDir != "" && strings.EqualFold(fm.remote.currentPath, destDir) {
		refreshRemote = fm.remote.currentPath
	}
	fm.mu.Unlock()
	if completed && !cs.isFileManagerOpen() {
		cs.markFileTransferCompleted("send", taskID, taskName, destDir, totalBytes)
	}
	if refreshRemote != "" {
		cs.navigateFilePane("remote", refreshRemote)
	} else {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) startDownloadSelectedFiles() {
	if cs == nil || !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		if cs != nil {
			cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		}
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	selected := selectedEntriesInOrder(&fm.remote)
	localDir := fm.local.currentPath
	fm.mu.Unlock()

	if len(selected) == 0 {
		cs.showSessionToast(tr("Select remote files or folders to download first"), badgeAccent)
		return
	}
	cs.startDownloadRemoteEntries(selected, localDir)
}

func (cs *controllerSession) handleFSDownloadAck(msg filetransfer.FSMessage) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	taskID := strings.TrimSpace(msg.TransferID)
	if taskID == "" {
		taskID = strings.TrimSpace(msg.RequestID)
	}
	if !msg.OK {
		if isRecoverableDownloadErrorCode(msg.ErrorCode) {
			cs.failResumableFileTask(taskID, localizeDownloadAckError(msg.ErrorCode, msg.Error))
			return
		}
		cs.failFileTask(taskID, localizeDownloadAckError(msg.ErrorCode, msg.Error))
		return
	}

	fm.mu.Lock()
	task := fm.tasksByID[taskID]
	localDir := fm.approvedDownloadDirs[taskID]
	if task == nil || task.status == "canceled" || task.status == "failed" {
		fm.mu.Unlock()
		return
	}
	task.ackReceived = true
	task.fileCount = task.resumeBaseFiles + msg.FileCount
	task.totalBytes = task.resumeBaseBytes + msg.TotalBytes
	fm.mu.Unlock()

	// Create any empty folders returned in the download plan safely inside localDir.
	if localDir != "" {
		for _, rel := range msg.EmptyDirs {
			cleanRel, err := filetransfer.SafeRelPath(rel)
			if err != nil {
				continue
			}
			if err := os.MkdirAll(filepath.Join(localDir, filepath.FromSlash(cleanRel)), 0o755); err != nil {
				cs.failFileTask(taskID, err.Error())
				_ = cs.sendFSMessage(filetransfer.FSMessage{
					Type:       filetransfer.FSMsgCancelTransfer,
					TransferID: taskID,
				})
				return
			}
		}
	}

	fm.mu.Lock()
	refreshLocal := ""
	completedNow := false
	if t := fm.tasksByID[taskID]; t != nil && t.status == "active" && (t.fileCount == 0 || t.filesDone >= t.fileCount) {
		t.status = "done"
		t.tone = badgeSuccess
		if t.totalBytes < t.sentBytes {
			t.totalBytes = t.sentBytes
		}
		t.detail = fmt.Sprintf(tr("Saved to %s"), localDir)
		delete(fm.approvedDownloadDirs, taskID)
		completedNow = true
		if normalizePanePathForCompare(fm.local.currentPath, fm.local.separator) == normalizePanePathForCompare(localDir, fm.local.separator) {
			refreshLocal = fm.local.currentPath
		}
	}
	fm.mu.Unlock()
	if completedNow && refreshLocal != "" {
		cs.navigateFilePane("local", refreshLocal)
		return
	}
	cs.updateSessionUI(func() {})
}

// resolveControllerDownloadDir strictly resolves local save directories ONLY
// from controller-approved TransferIDs, never trusting remote Manifest.DestDir.
func (cs *controllerSession) resolveControllerDownloadDir(manifest filetransfer.Manifest) (string, error) {
	transferID := strings.TrimSpace(manifest.TransferID)
	if cs == nil || transferID == "" {
		return "", nil
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return "", errors.New("file manager is unavailable for download")
	}
	fm.mu.Lock()
	dir, ok := fm.approvedDownloadDirs[transferID]
	fm.mu.Unlock()
	if !ok || strings.TrimSpace(dir) == "" {
		return "", errors.New("download transfer was canceled or is no longer authorized")
	}
	return dir, nil
}

func (cs *controllerSession) updateDownloadTaskFromEvent(ev filetransfer.Event) bool {
	if cs == nil || strings.TrimSpace(ev.Manifest.TransferID) == "" {
		return false
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return false
	}
	taskID := ev.Manifest.TransferID
	fm.mu.Lock()
	task := fm.tasksByID[taskID]
	if task == nil {
		fm.mu.Unlock()
		return false
	}
	if task.status == "canceled" || task.status == "done" || task.status == "failed" {
		fm.mu.Unlock()
		return true
	}
	var refreshLocal string
	shouldRedraw := true
	switch ev.Type {
	case "start", "progress":
		if task.curFileID != ev.Manifest.ID {
			task.curFileID = ev.Manifest.ID
			task.curSent = 0
		}
		task.curSent = ev.Sent
		task.sentBytes = task.baseSent + task.curSent
		if task.totalBytes <= 0 {
			task.totalBytes = ev.Total
		}
		detail := formatTransferProgress(task.sentBytes, task.totalBytes)
		if task.fileCount > 1 {
			detail = fmt.Sprintf("(%d/%d) %s", min(task.filesDone+1, task.fileCount), task.fileCount, detail)
		}
		task.detail = detail
		if ev.Type == "progress" {
			nowMs := time.Now().UnixMilli()
			prevMs := fm.lastDownloadUIAt.Load()
			if nowMs-prevMs < 100 || !fm.lastDownloadUIAt.CompareAndSwap(prevMs, nowMs) {
				shouldRedraw = false
			}
		} else {
			fm.lastDownloadUIAt.Store(time.Now().UnixMilli())
		}
	case "complete":
		task.baseSent += ev.Total
		task.curSent = 0
		task.curFileID = ""
		task.filesDone++
		task.sentBytes = task.baseSent
		if rel := strings.TrimSpace(ev.Manifest.RelPath); rel != "" {
			if task.completedRelPaths == nil {
				task.completedRelPaths = make(map[string]bool)
			}
			task.completedRelPaths[rel] = true
		} else if name := strings.TrimSpace(ev.Manifest.Name); name != "" {
			if task.completedRelPaths == nil {
				task.completedRelPaths = make(map[string]bool)
			}
			task.completedRelPaths[name] = true
		}
		if task.ackReceived && task.filesDone >= task.fileCount {
			task.status = "done"
			task.tone = badgeSuccess
			if task.totalBytes < task.sentBytes {
				task.totalBytes = task.sentBytes
			}
			task.detail = fmt.Sprintf(tr("Saved to %s"), task.targetDir)
			delete(fm.approvedDownloadDirs, taskID)
			if normalizePanePathForCompare(fm.local.currentPath, fm.local.separator) == normalizePanePathForCompare(task.targetDir, fm.local.separator) {
				refreshLocal = fm.local.currentPath
			}
		} else if task.fileCount > 1 {
			task.detail = fmt.Sprintf("(%d/%d) %s", task.filesDone, task.fileCount, formatTransferProgress(task.sentBytes, task.totalBytes))
		} else {
			task.detail = formatTransferProgress(task.sentBytes, task.totalBytes)
		}
	case "cancel":
		if ev.CancelReason == filetransfer.CancelReasonDisconnect || !cs.filesReadyAtomic.Load() {
			task.status = "failed"
			task.tone = badgeDanger
			task.detail = tr("File transfer channel disconnected")
			task.resumable = len(task.remotePaths) > 0 && strings.TrimSpace(task.destDir) != ""
		} else {
			task.status = "canceled"
			task.resumable = false
			task.tone = badgeNeutral
			task.detail = tr("Canceled")
		}
		delete(fm.approvedDownloadDirs, taskID)
	}
	fm.mu.Unlock()
	if refreshLocal != "" {
		cs.navigateFilePane("local", refreshLocal)
	} else if shouldRedraw {
		cs.updateSessionUI(func() {})
	}
	return true
}

func (cs *controllerSession) failFileTask(taskID, reason string) {
	fm := cs.ensureFileManager()
	if fm == nil || taskID == "" {
		return
	}
	var isDownload bool
	fm.mu.Lock()
	if task := fm.tasksByID[taskID]; task != nil && task.status != "canceled" && task.status != "done" && task.status != "failed" {
		task.status = "failed"
		task.resumable = false
		task.tone = badgeDanger
		task.detail = reason
		isDownload = task.direction == "download"
	}
	delete(fm.approvedDownloadDirs, taskID)
	fm.mu.Unlock()
	if isDownload {
		cs.cancelReceivingTransfer(taskID)
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) failActiveFileManagerTasks(reason string) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	fm := cs.fileMgr
	cs.mu.Unlock()
	if fm == nil {
		return
	}
	var failedDownloads []string
	changed := false
	lowerReason := strings.ToLower(reason)
	recoverable := strings.Contains(lowerReason, "insufficient disk space") ||
		strings.Contains(lowerReason, "resume is already active")
	fm.mu.Lock()
	for _, t := range fm.tasks {
		if t.status == "active" {
			t.runGen++
			t.status = "failed"
			t.tone = badgeDanger
			t.detail = reason
			if recoverable {
				t.resumable = (t.direction == "upload" && len(t.items) > 0) ||
					(t.direction == "download" && len(t.remotePaths) > 0 && strings.TrimSpace(t.destDir) != "")
				t.markDisconnectCancel()
			} else {
				t.resumable = false
				t.cancel()
			}
			if t.direction == "download" {
				delete(fm.approvedDownloadDirs, t.id)
				if !recoverable {
					failedDownloads = append(failedDownloads, t.id)
				}
			}
			changed = true
		}
	}
	fm.mu.Unlock()
	for _, id := range failedDownloads {
		cs.cancelReceivingTransfer(id)
	}
	if changed {
		cs.updateSessionUI(func() {})
	}
}

func openLocalPathInOS(target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	dir := filepath.Clean(target)
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	go func() {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", dir)
		case "windows":
			cmd = exec.Command("explorer.exe", dir)
		default:
			cmd = exec.Command("xdg-open", dir)
		}
		_ = cmd.Run()
	}()
}
