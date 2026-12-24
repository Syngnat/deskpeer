package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	fsMaxMutOpQueue         = 64
	fsMaxConcurrentReadReqs = 4
)

type fsDownloadHandle struct {
	seq    uint64
	cancel context.CancelFunc
}

func (s *liveSession) fsChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.FS
}

func (s *liveSession) sendFSMessage(msg filetransfer.FSMessage) error {
	dc := s.fsChannel()
	if dc == nil {
		return errors.New("fs channel is not ready")
	}
	payload, err := filetransfer.EncodeFSMessage(msg)
	if err != nil {
		return err
	}
	s.fsSendMu.Lock()
	defer s.fsSendMu.Unlock()
	if !waitAgentBackpressure(
		s.sessionContext(),
		func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
		dc.BufferedAmount,
		s.done,
		s.sessionContext().Done(),
		agentBackpressureTimeout,
	) {
		return errors.New("fs channel backpressure or closed")
	}
	return dc.Send(payload)
}

func (s *liveSession) sendFilesMode() {
	control := s.controlChannel()
	if control == nil {
		return
	}
	enabled := true
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:    protocol.ControlFilesMode,
		Enabled: &enabled,
	})
}

func (s *liveSession) attachFSChannel(dc *webrtc.DataChannel) {
	if dc == nil {
		return
	}
	if s.agentOnly || s.shellOnly || s.portForwardOnly {
		return
	}
	s.channelsMu.Lock()
	s.channels.FS = dc
	s.channelsMu.Unlock()
	dc.OnOpen(func() {
		go s.sendFSHello("")
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		data := append([]byte(nil), msg.Data...)
		s.handleFSMessage(data)
	})
	dc.OnClose(func() {
		go s.stopFS()
	})
}

func (s *liveSession) stopFS() {
	if s == nil {
		return
	}
	s.fsMu.Lock()
	s.fsClosed = true
	s.fsMutOps = nil
	s.fsMu.Unlock()
	s.cancelFSDownload("")
}

func (s *liveSession) tryAcquireFSReadSlot() bool {
	s.fsMu.Lock()
	if s.fsClosed {
		s.fsMu.Unlock()
		return false
	}
	if s.fsReadSem == nil {
		s.fsReadSem = make(chan struct{}, fsMaxConcurrentReadReqs)
	}
	sem := s.fsReadSem
	s.fsMu.Unlock()
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *liveSession) releaseFSReadSlot() {
	s.fsMu.Lock()
	sem := s.fsReadSem
	s.fsMu.Unlock()
	if sem != nil {
		<-sem
	}
}

func (s *liveSession) enqueueFSMutOp(req filetransfer.FSMessage) bool {
	s.fsMu.Lock()
	defer s.fsMu.Unlock()
	if s.fsClosed || (s.ctx != nil && s.ctx.Err() != nil) {
		return true
	}
	if len(s.fsMutOps) >= fsMaxMutOpQueue {
		return false
	}
	s.fsMutOps = append(s.fsMutOps, req)
	if !s.fsMutRunning {
		s.fsMutRunning = true
		go s.runFSMutWorker()
	}
	return true
}

func (s *liveSession) runFSMutWorker() {
	for {
		s.fsMu.Lock()
		if s.fsClosed || (s.ctx != nil && s.ctx.Err() != nil) || len(s.fsMutOps) == 0 {
			if s.fsClosed {
				s.fsMutOps = nil
			}
			s.fsMutRunning = false
			s.fsMu.Unlock()
			return
		}
		req := s.fsMutOps[0]
		s.fsMutOps = s.fsMutOps[1:]
		s.fsMu.Unlock()

		if !s.currentPermissions().Files {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      req.Type,
				RequestID: req.RequestID,
				Path:      req.Path,
				OK:        false,
				Error:     "File transfer is disabled on the remote device.",
				ErrorCode: string(protocol.ErrorCodeFileTransfer),
			})
			continue
		}
		switch req.Type {
		case filetransfer.FSMsgMkdir:
			s.handleFSMkdir(req)
		case filetransfer.FSMsgRename:
			s.handleFSRename(req)
		case filetransfer.FSMsgDelete:
			s.handleFSDelete(req)
		}
	}
}

func (s *liveSession) resolveAgentUserHomeDir() (string, error) {
	if winlock.IsRunningAsSystem() {
		home, err := winlock.ActiveConsoleUserHomeDir()
		home = strings.TrimSpace(home)
		if err != nil || home == "" || winlock.IsSystemProfileDir(home) {
			return "", agentcli.ErrNoActiveConsoleUser
		}
		return home, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(home), nil
}

func (s *liveSession) resolveAgentFSContext() (homeDir, dlDir string, err error) {
	homeDir, err = s.resolveAgentUserHomeDir()
	if err != nil {
		return "", "", err
	}
	if envDir := strings.TrimSpace(os.Getenv("DESKPEER_DOWNLOAD_DIR")); envDir != "" {
		dlDir = envDir
	} else if homeDir != "" {
		dlDir = filepath.Join(homeDir, "Downloads", "DeskPeer")
	} else {
		dlDir = downloadDir()
	}
	return homeDir, dlDir, nil
}

func (s *liveSession) sendFSHello(requestID string) {
	if !s.currentPermissions().Files {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgHello,
			RequestID: requestID,
			OK:        false,
			Error:     "File transfer is disabled on the remote device.",
			ErrorCode: string(protocol.ErrorCodeFileTransfer),
		})
		return
	}
	homeDir, dlDir, err := s.resolveAgentFSContext()
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgHello,
			RequestID: requestID,
			OK:        false,
			Error:     err.Error(),
			ErrorCode: string(protocol.ErrorCodeFileTransfer),
		})
		return
	}
	var roots []filetransfer.FSRoot
	var initialPath string
	if !s.isExternalGuest() && strings.TrimSpace(s.initialCwd) != "" {
		if realInit, dErr := validateEscalationDir(s.initialCwd); dErr == nil {
			initialPath = realInit
		}
	}
	if err := winlock.WithActiveConsoleUserFS(func() error {
		roots = filetransfer.ListRoots(homeDir, dlDir)
		return nil
	}); err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgHello,
			RequestID: requestID,
			OK:        false,
			Error:     err.Error(),
			ErrorCode: string(protocol.ErrorCodeFileTransfer),
		})
		return
	}
	if initialPath != "" {
		label := filepath.Base(initialPath)
		if label == "" || label == "." || label == string(filepath.Separator) {
			label = initialPath
		}
		roots = append([]filetransfer.FSRoot{{
			ID:    "workspace",
			Label: label,
			Path:  initialPath,
			Kind:  "quick",
		}}, roots...)
	}
	name := deviceName()
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgHello,
		RequestID:   requestID,
		OK:          true,
		Path:        initialPath,
		Platform:    runtime.GOOS,
		DeviceName:  name,
		Separator:   string(filepath.Separator),
		HomeDir:     homeDir,
		DownloadDir: dlDir,
		Roots:       roots,
	})
}

func (s *liveSession) handleFSMessage(data []byte) {
	if s == nil || s.agentOnly || s.shellOnly {
		return
	}
	req, err := filetransfer.DecodeFSMessage(data)
	if err != nil {
		return
	}
	// Always honor cancel_transfer synchronously in SCTP arrival order, even if
	// permissions were concurrently revoked, so cancels never race behind downloads.
	if req.Type == filetransfer.FSMsgCancelTransfer {
		s.cancelFSDownload(req.TransferID)
		return
	}
	if !s.currentPermissions().Files {
		replyType := req.Type
		if replyType == filetransfer.FSMsgDownload {
			replyType = filetransfer.FSMsgDownloadAck
		}
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       replyType,
			RequestID:  req.RequestID,
			TransferID: req.TransferID,
			Path:       req.Path,
			OK:         false,
			Error:      "File transfer is disabled on the remote device.",
			ErrorCode:  string(protocol.ErrorCodeFileTransfer),
		})
		return
	}

	switch req.Type {
	case filetransfer.FSMsgMkdir, filetransfer.FSMsgRename, filetransfer.FSMsgDelete:
		if !s.enqueueFSMutOp(req) {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      req.Type,
				RequestID: req.RequestID,
				Path:      req.Path,
				OK:        false,
				Error:     "too many pending file operations",
				ErrorCode: "too_many_requests",
			})
		}
	case filetransfer.FSMsgHello, filetransfer.FSMsgRoots:
		if !s.tryAcquireFSReadSlot() {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      req.Type,
				RequestID: req.RequestID,
				OK:        false,
				Error:     "too many concurrent file requests",
				ErrorCode: "too_many_requests",
			})
			return
		}
		go func() {
			defer s.releaseFSReadSlot()
			s.sendFSHello(req.RequestID)
		}()
	case filetransfer.FSMsgList:
		if !s.tryAcquireFSReadSlot() {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgList,
				RequestID: req.RequestID,
				Path:      req.Path,
				OK:        false,
				Error:     "too many concurrent file requests",
				ErrorCode: "too_many_requests",
			})
			return
		}
		go func() {
			defer s.releaseFSReadSlot()
			s.handleFSList(req)
		}()
	case filetransfer.FSMsgDownload:
		s.startFSDownload(req)
	}
}

func (s *liveSession) handleFSList(req filetransfer.FSMessage) {
	homeDir, dlDir, err := s.resolveAgentFSContext()
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgList,
			RequestID: req.RequestID,
			Path:      req.Path,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	var (
		resolved string
		parent   string
		entries  []filetransfer.FSEntry
	)
	err = winlock.WithActiveConsoleUserFS(func() error {
		if strings.TrimSpace(req.Path) != "" {
			cleaned, verr := filetransfer.ValidateAbsoluteHostPath(req.Path)
			if verr != nil {
				return verr
			}
			if winlock.IsRunningAsSystem() {
				if rerr := winlock.RejectReparsePointPath(cleaned); rerr != nil {
					return rerr
				}
			}
		}
		var lerr error
		resolved, parent, entries, lerr = filetransfer.ListDir(req.Path, homeDir, dlDir)
		return lerr
	})
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgList,
			RequestID: req.RequestID,
			Path:      req.Path,
			Parent:    parent,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	frames, err := filetransfer.EncodeFSListResponses(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgList,
		RequestID: req.RequestID,
		Path:      resolved,
		Parent:    parent,
		OK:        true,
	}, entries)
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgList,
			RequestID: req.RequestID,
			Path:      resolved,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	dc := s.fsChannel()
	if dc == nil {
		return
	}
	s.fsSendMu.Lock()
	defer s.fsSendMu.Unlock()
	for _, frame := range frames {
		if !waitAgentBackpressure(
			s.sessionContext(),
			func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
			dc.BufferedAmount,
			s.done,
			s.sessionContext().Done(),
			agentBackpressureTimeout,
		) {
			return
		}
		if err := dc.Send(frame); err != nil {
			return
		}
	}
}

func (s *liveSession) handleFSMkdir(req filetransfer.FSMessage) {
	var created filetransfer.FSEntry
	err := winlock.WithActiveConsoleUserFS(func() error {
		cleanedParent, verr := filetransfer.ValidateAbsoluteHostPath(req.Path)
		if verr != nil {
			return verr
		}
		safeName, serr := filetransfer.SafeName(req.Name)
		if serr != nil || safeName == "" || safeName == "." || safeName == ".." {
			return errors.New("invalid folder name")
		}
		if winlock.IsRunningAsSystem() {
			if rerr := winlock.RejectReparsePointPath(cleanedParent); rerr != nil {
				return rerr
			}
			if rerr := winlock.RejectReparsePointPath(filepath.Join(cleanedParent, safeName)); rerr != nil {
				return rerr
			}
		}
		var merr error
		created, merr = filetransfer.MakeDir(cleanedParent, req.Name)
		return merr
	})
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgMkdir,
			RequestID: req.RequestID,
			Path:      req.Path,
			Name:      req.Name,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	s.addHostAudit("file", fmt.Sprintf("新建远端目录 %s", created.Path))
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgMkdir,
		RequestID: req.RequestID,
		Path:      req.Path,
		NewPath:   created.Path,
		Entry:     &created,
		OK:        true,
	})
}

func (s *liveSession) handleFSRename(req filetransfer.FSMessage) {
	homeDir, err := s.resolveAgentUserHomeDir()
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgRename,
			RequestID: req.RequestID,
			Path:      req.Path,
			Name:      req.Name,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	var newPath string
	err = winlock.WithActiveConsoleUserFS(func() error {
		cleanedOld, verr := filetransfer.ValidateAbsoluteHostPath(req.Path)
		if verr != nil {
			return verr
		}
		safeName, serr := filetransfer.SafeName(req.Name)
		if serr != nil || safeName == "" || safeName == "." || safeName == ".." {
			return errors.New("invalid new name")
		}
		if winlock.IsRunningAsSystem() {
			if rerr := winlock.RejectReparsePointPath(cleanedOld); rerr != nil {
				return rerr
			}
			if rerr := winlock.RejectReparsePointPath(filepath.Join(filepath.Dir(cleanedOld), safeName)); rerr != nil {
				return rerr
			}
		}
		var rerr error
		newPath, rerr = filetransfer.RenamePathProtected(cleanedOld, req.Name, homeDir)
		return rerr
	})
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgRename,
			RequestID: req.RequestID,
			Path:      req.Path,
			Name:      req.Name,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	s.addHostAudit("file", fmt.Sprintf("重命名 %s → %s", req.Path, newPath))
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgRename,
		RequestID: req.RequestID,
		Path:      req.Path,
		NewPath:   newPath,
		OK:        true,
	})
}

func (s *liveSession) handleFSDelete(req filetransfer.FSMessage) {
	homeDir, err := s.resolveAgentUserHomeDir()
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgDelete,
			RequestID: req.RequestID,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	err = winlock.WithActiveConsoleUserFS(func() error {
		if winlock.IsRunningAsSystem() {
			for _, p := range req.Paths {
				cleaned, verr := filetransfer.ValidateAbsoluteHostPath(p)
				if verr != nil {
					return verr
				}
				if rerr := winlock.RejectReparsePointPath(cleaned); rerr != nil {
					return rerr
				}
			}
		}
		return filetransfer.DeletePaths(req.Paths, homeDir)
	})
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgDelete,
			RequestID: req.RequestID,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	s.addHostAudit("file", fmt.Sprintf("删除 %d 个远端项目", len(req.Paths)))
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgDelete,
		RequestID: req.RequestID,
		OK:        true,
	})
}

func (s *liveSession) startFSDownload(req filetransfer.FSMessage) {
	transferID := strings.TrimSpace(req.TransferID)
	if transferID == "" {
		transferID = req.RequestID
	}
	if transferID == "" {
		transferID = protocol.NewID()
	}
	if len(req.Paths) == 0 {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      "no paths selected for download",
		})
		return
	}
	dc := s.filesChannel()
	if dc == nil || !s.filesReady.Load() {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      "file transfer channel is not ready",
		})
		return
	}

	dlCtx, dlCancel := context.WithCancel(s.sessionContext())
	s.fsDownloadMu.Lock()
	if s.fsDownloadCancels == nil {
		s.fsDownloadCancels = make(map[string]fsDownloadHandle)
	}
	if _, duplicate := s.fsDownloadCancels[transferID]; duplicate {
		s.fsDownloadMu.Unlock()
		dlCancel()
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      "transfer id is already active",
		})
		return
	}
	s.fsDownloadSeq++
	seq := s.fsDownloadSeq
	s.fsDownloadCancels[transferID] = fsDownloadHandle{seq: seq, cancel: dlCancel}
	s.fsDownloadMu.Unlock()

	cleanupHandle := func() {
		dlCancel()
		s.fsDownloadMu.Lock()
		if cur, ok := s.fsDownloadCancels[transferID]; ok && cur.seq == seq {
			delete(s.fsDownloadCancels, transferID)
		}
		s.fsDownloadMu.Unlock()
	}

	if !s.tryAcquireFSReadSlot() {
		cleanupHandle()
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      "too many concurrent file requests",
			ErrorCode:  "too_many_requests",
		})
		return
	}

	go func() {
		defer s.releaseFSReadSlot()
		s.runFSDownload(req, transferID, dc, dlCtx, cleanupHandle)
	}()
}

func (s *liveSession) runFSDownload(req filetransfer.FSMessage, transferID string, dc *webrtc.DataChannel, dlCtx context.Context, cleanupHandle func()) {
	defer cleanupHandle()

	var (
		items      []filetransfer.TransferItem
		totalBytes int64
	)
	err := winlock.WithActiveConsoleUserFS(func() error {
		if winlock.IsRunningAsSystem() {
			for _, p := range req.Paths {
				cleaned, verr := filetransfer.ValidateAbsoluteHostPath(p)
				if verr != nil {
					return verr
				}
				if rerr := winlock.RejectReparsePointPath(cleaned); rerr != nil {
					return rerr
				}
			}
		}
		var cerr error
		items, totalBytes, cerr = filetransfer.CollectTransferItemsContext(dlCtx, req.Paths)
		return cerr
	})
	if err != nil {
		if dlCtx.Err() != nil {
			return
		}
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      err.Error(),
			ErrorCode:  string(protocol.ErrorCodeFileTransfer),
		})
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

	if err := s.sendFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		RequestID:  req.RequestID,
		TransferID: transferID,
		OK:         true,
		FileCount:  len(fileItems),
		TotalBytes: totalBytes,
		EmptyDirs:  emptyDirs,
	}); err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      err.Error(),
			ErrorCode:  string(protocol.ErrorCodeFileTransfer),
		})
		return
	}
	if len(fileItems) == 0 {
		return
	}

	combinedDone := make(chan struct{})
	taskDone := make(chan struct{})
	defer close(taskDone)
	go func() {
		select {
		case <-dlCtx.Done():
		case <-s.done:
		case <-taskDone:
		}
		close(combinedDone)
	}()

	s.sendFilesMu.Lock()
	defer s.sendFilesMu.Unlock()
	s.setOutgoingFileActive(true)
	defer s.setOutgoingFileActive(false)

	failDownload := func(errMsg string) {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      errMsg,
			ErrorCode:  string(protocol.ErrorCodeFileTransfer),
		})
		s.sendControlError(protocol.ErrorCodeFileTransfer, errMsg)
	}

	for _, item := range fileItems {
		select {
		case <-combinedDone:
			return
		default:
		}
		if !s.currentPermissions().Files {
			failDownload("File transfer is disabled on the remote device.")
			return
		}
		opened, sendErr := s.openUserFileSafe(item.LocalPath)
		if sendErr == nil {
			_, sendErr = filetransfer.SendOpenedFileWithOptions(
				combinedDone,
				opened,
				filepath.Base(item.LocalPath),
				dc.Send,
				dc.BufferedAmount,
				nil,
				filetransfer.SendOptions{
					RelPath:    item.RelPath,
					TransferID: transferID,
				},
			)
			_ = opened.Close()
		}
		if sendErr != nil {
			if dlCtx.Err() == nil && s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("remote download file failed", "path", item.LocalPath, "transfer_id", transferID, "err", sendErr)
			}
			if dlCtx.Err() == nil {
				failDownload(fmt.Sprintf("Download %s failed: %v", item.RelPath, sendErr))
			}
			return
		}
	}
	s.addHostAudit("file", fmt.Sprintf("已向控制端发送 %d 个文件", len(fileItems)))
}

func (s *liveSession) cancelFSDownload(transferID string) {
	if s == nil {
		return
	}
	transferID = strings.TrimSpace(transferID)
	s.fsDownloadMu.Lock()
	defer s.fsDownloadMu.Unlock()
	if transferID == "" {
		for id, handle := range s.fsDownloadCancels {
			handle.cancel()
			delete(s.fsDownloadCancels, id)
		}
		return
	}
	if handle, ok := s.fsDownloadCancels[transferID]; ok {
		handle.cancel()
		delete(s.fsDownloadCancels, transferID)
	}
}

func (s *liveSession) resolveAgentUploadDestDir(manifest filetransfer.Manifest) (string, error) {
	destDir := strings.TrimSpace(manifest.DestDir)
	if destDir == "" {
		return "", nil
	}
	cleaned, err := filetransfer.ValidateAbsoluteHostPath(destDir)
	if err != nil {
		return "", err
	}
	if winlock.IsRunningAsSystem() {
		if err := winlock.RejectReparsePointPath(cleaned); err != nil {
			return "", err
		}
	}
	linfo, err := os.Lstat(cleaned)
	if err != nil {
		return "", errors.New("destination directory is unavailable")
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("destination directory cannot be a symlink")
	}
	if !linfo.IsDir() {
		return "", errors.New("destination directory is unavailable")
	}
	return cleaned, nil
}
