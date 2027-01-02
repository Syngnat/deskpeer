package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

const maxHostDroppedFiles = 32

func (cs *controllerSession) setFileDragOver(over bool) {
	if cs == nil {
		return
	}
	prev := cs.fileDragOver.Swap(over)
	if over {
		cs.handleOccludedPresenterBeforeHide()
	}
	if prev != over {
		cs.markUIStateDirty()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) isAgentReadyToSend() bool {
	if cs == nil || !cs.isAgentMode() || cs.agent == nil {
		return false
	}
	as := cs.agent
	as.mu.Lock()
	defer as.mu.Unlock()
	if as.viewMode != 0 || strings.TrimSpace(as.selectedAgentID) == "" || strings.TrimSpace(as.currentCwd) == "" {
		return false
	}
	if desc := findAgentDescriptor(as.agents, as.selectedAgentID); desc != nil && !agentDescriptorSelectable(*desc) {
		return false
	}
	return true
}

func (cs *controllerSession) canAcceptDroppedFiles() bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || cs.isShellMode() {
		return false
	}
	if cs.isAgentMode() {
		return cs.isAgentReadyToSend()
	}
	return cs.filesAvailable() && cs.permissionSnapshot().Files
}

// sanitizeDroppedLocalPaths deduplicates dropped OS file/folder paths and
// filters out missing or symlinked entries.
func sanitizeDroppedLocalPaths(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if _, dup := seen[clean]; dup {
			continue
		}
		info, err := os.Lstat(clean)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// handleDroppedLocalPaths uploads OS-dropped files or folders from the local
// controller to the remote host. When explicitDestDir is empty (drop onto the
// live remote desktop canvas), files save into the remote default download dir
// while preserving dropped folder hierarchies.
func (cs *controllerSession) handleDroppedLocalPaths(rawPaths []string, explicitDestDir string) {
	if cs == nil {
		return
	}
	cs.setFileDragOver(false)
	if cs.closed.Load() || cs.ended.Load() || cs.isShellMode() {
		return
	}
	if cs.isAgentMode() {
		if !cs.isAgentReadyToSend() {
			return
		}
		paths := sanitizeDroppedLocalPaths(rawPaths)
		if len(paths) == 0 {
			cs.showSessionToast(tr("No valid local files or folders to send"), badgeNeutral)
			return
		}
		cs.attachAgentLocalFiles(paths)
		return
	}
	if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return
	}
	paths := sanitizeDroppedLocalPaths(rawPaths)
	if len(paths) == 0 {
		cs.showSessionToast(tr("No valid local files or folders to send"), badgeNeutral)
		return
	}
	cs.startUploadPathsToRemote(paths, strings.TrimSpace(explicitDestDir))
}

func (cs *controllerSession) startUploadPathsToRemote(paths []string, remoteDir string) {
	if cs == nil || len(paths) == 0 {
		return
	}
	if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	if remoteDir == "" {
		fm.mu.Lock()
		if cs.isFileManagerOpen() && fm.remote.currentPath != "" {
			remoteDir = fm.remote.currentPath
		} else if fm.remote.downloadDir != "" {
			remoteDir = fm.remote.downloadDir
		}
		fm.mu.Unlock()
	}

	displayName := filepath.Base(paths[0])
	if len(paths) > 1 {
		displayName = fmt.Sprintf(tr("%s and %d more"), displayName, len(paths)-1)
	}
	if !cs.isFileManagerOpen() {
		cs.updateFileTransfer("send", "", displayName, tr("Preparing file…"), 0, -1, true, badgeAccent, 0)
	}

	go func() {
		maxFileLimit := filetransfer.MaxFileSize
		maxBatchLimit := filetransfer.MaxFolderTransferBytes
		if !cs.peerHasFSCap(filetransfer.FSCapLargeFiles) {
			maxFileLimit = filetransfer.LegacyMaxFileSize
			maxBatchLimit = filetransfer.LegacyMaxFolderTransferBytes
		}
		items, totalBytes, err := filetransfer.CollectTransferItemsWithLimits(nil, paths, maxFileLimit, maxBatchLimit)
		if err != nil {
			msg := localizeFileTransferError(err)
			if !cs.isFileManagerOpen() {
				cs.updateFileTransfer("send", "", displayName, msg, 0, 0, false, badgeDanger, 0)
			}
			cs.showSessionToast(msg, badgeDanger)
			return
		}
		var fileItems []filetransfer.TransferItem
		var emptyDirs []string
		for _, it := range items {
			if it.IsDir {
				emptyDirs = append(emptyDirs, it.RelPath)
			} else {
				fileItems = append(fileItems, it)
			}
		}
		if !fm.fsReady.Load() {
			emptyDirs = nil
		}

		taskID := protocol.NewID()
		task := &fileTransferTask{
			id:         taskID,
			direction:  "upload",
			name:       displayName,
			targetDir:  remoteDir,
			status:     "queued",
			detail:     tr("Queued for upload…"),
			totalBytes: totalBytes,
			fileCount:  len(fileItems),
			tone:       badgeAccent,
			runGen:     1,
			cancelCh:   make(chan struct{}),
			items:      fileItems,
			emptyDirs:  emptyDirs,
			destDir:    remoteDir,
		}
		fm.mu.Lock()
		fm.tasks = append(fm.tasks, task)
		fm.tasksByID[taskID] = task
		fm.queueExpanded = true
		fm.local.selected = make(map[string]bool)
		gen := task.runGen
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})

		fm.uploadWorkerOnce.Do(func() {
			go cs.runUploadWorker()
		})
		select {
		case fm.uploadQueue <- uploadQueueItem{taskID: taskID, gen: gen}:
		case <-cs.done:
		}
	}()
}

// dragUploadLocalEntry uploads a row dragged from the Local pane to the Remote
// pane. If the dragged row is part of a multi-selection, all selected local
// rows upload together.
func (cs *controllerSession) dragUploadLocalEntry(path string) {
	if cs == nil || strings.TrimSpace(path) == "" {
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	var paths []string
	if fm.local.selected[path] {
		for _, e := range selectedEntriesInOrder(&fm.local) {
			paths = append(paths, e.Path)
		}
	} else {
		paths = []string{path}
	}
	remoteDir := fm.remote.currentPath
	if remoteDir == "" {
		remoteDir = fm.remote.downloadDir
		if remoteDir == "" {
			remoteDir = fm.remote.homeDir
		}
	}
	fm.mu.Unlock()
	if remoteDir == "" {
		cs.showSessionToast(tr("Enter a remote folder before uploading"), badgeAccent)
		return
	}
	cs.startUploadPathsToRemote(paths, remoteDir)
}

// dragDownloadRemoteEntry downloads a row dragged from the Remote pane to the
// Local pane. If the dragged row is part of a multi-selection, all selected
// remote rows download together.
func (cs *controllerSession) dragDownloadRemoteEntry(path string) {
	if cs == nil || strings.TrimSpace(path) == "" {
		return
	}
	if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	var selected []filetransfer.FSEntry
	if fm.remote.selected[path] {
		selected = selectedEntriesInOrder(&fm.remote)
	} else {
		for _, e := range fm.remote.entries {
			if e.Path == path {
				selected = []filetransfer.FSEntry{e}
				break
			}
		}
		if len(selected) == 0 {
			selected = []filetransfer.FSEntry{{Name: filepath.Base(path), Path: path}}
		}
	}
	localDir := fm.local.currentPath
	fm.mu.Unlock()
	cs.startDownloadRemoteEntries(selected, localDir)
}

func (cs *controllerSession) startDownloadRemoteEntries(selected []filetransfer.FSEntry, localDir string) {
	if cs == nil || len(selected) == 0 {
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	if localDir == "" {
		localDir = sessionDownloadDir()
		_ = os.MkdirAll(localDir, 0o755)
	}
	paths := make([]string, len(selected))
	for i, e := range selected {
		paths[i] = e.Path
	}
	displayName := selected[0].Name
	if len(selected) > 1 {
		displayName = fmt.Sprintf(tr("%s and %d more"), selected[0].Name, len(selected)-1)
	}

	taskID := protocol.NewID()
	task := &fileTransferTask{
		id:          taskID,
		direction:   "download",
		name:        displayName,
		targetDir:   localDir,
		localPath:   localDir,
		status:      "active",
		detail:      tr("Requesting download from remote device…"),
		tone:        badgeAccent,
		cancelCh:    make(chan struct{}),
		remotePaths: append([]string(nil), paths...),
		destDir:     localDir,
	}

	fm.mu.Lock()
	fm.tasks = append(fm.tasks, task)
	fm.tasksByID[taskID] = task
	fm.approvedDownloadDirs[taskID] = localDir
	fm.queueExpanded = true
	fm.remote.selected = make(map[string]bool)
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownload,
		RequestID:  taskID,
		TransferID: taskID,
		Paths:      paths,
	}); err != nil {
		cs.failFileTask(taskID, err.Error())
	}
}

// handleHostOverlayDroppedFiles sends files dropped onto the Host overlay dock
// from the controlled machine straight to the active remote controller.
func (a *app) handleHostOverlayDroppedFiles(rawPaths []string) {
	if a == nil || !a.hostSessionActive || a.hostSession.SessionID == "" || !a.hostSession.Permissions.Files {
		return
	}
	sessionID := a.hostSession.SessionID
	paths := sanitizeDroppedLocalPaths(rawPaths)
	if len(paths) == 0 {
		return
	}
	go func() {
		items, _, err := filetransfer.CollectTransferItems(paths)
		if err != nil {
			a.update(func() {
				a.err = localizeFileTransferError(err)
			})
			return
		}
		cmdDir := hostsession.CommandQueueDir(hostsession.CommandPath())
		sent := 0
		for _, it := range items {
			if it.IsDir {
				continue
			}
			if sent >= maxHostDroppedFiles {
				break
			}
			if err := hostsession.EnqueueSendFile(cmdDir, sessionID, it.LocalPath); err != nil {
				a.update(func() {
					a.err = tr("Could not send the file.")
				})
				return
			}
			sent++
		}
		if sent > 0 {
			a.update(func() {
				a.status = fmt.Sprintf(tr("Sending %d file(s) to controller…"), sent)
				a.err = ""
			})
		}
	}()
}

// renderLegacyVideoDropOverlay draws the 12T/Minimal file drop target hint over
// the remote desktop video stage while external OS files are dragged over it.
func renderLegacyVideoDropOverlay(c *ui.Context, p palette, allowed bool) {
	borderCol := p.Accent
	badgeBG := p.AccentSoft
	iconCol := p.Accent
	title := tr("Drop files or folders to send to remote device")
	subtitle := tr("Saved to the remote DeskPeer Downloads folder")
	if !allowed {
		borderCol = p.Warning
		badgeBG = p.WarningSoft
		iconCol = p.Warning
		title = tr("File transfer is disabled for this session")
		subtitle = tr("Enable file transfer permission on the remote device first")
	}
	ui.Column(c).
		Absolute().
		Top(14).Right(14).Bottom(14).Left(14).
		Radius(14).
		Background(ui.RGBA(0, 0, 0, 0.52)).
		Border(2, borderCol).
		Center().
		PassThrough().
		Children(func() {
			ui.Column(c).
				Padding(18, 26).
				Radius(14).
				Background(p.CardBG).
				Border(1, borderCol).
				Gap(8).
				AlignItems(ui.Center).
				PassThrough().
				Children(func() {
					ui.Column(c).Width(42).Height(42).Radius(21).Background(badgeBG).Center().PassThrough().Children(func() {
						ui.Icon(c, icons.SVG(icons.FileUpload)).Size(20, 20).TextColor(iconCol).PassThrough()
					})
					ui.Text(c, title).FontSize(14).FontWeight(700).TextColor(p.Text).PassThrough()
					ui.Text(c, subtitle).FontSize(12).TextColor(p.TextMuted).PassThrough()
				})
		})
}
