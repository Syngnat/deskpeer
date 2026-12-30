package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	fsMaxMutOpQueue           = 64
	fsMaxConcurrentReadReqs   = 4
	fsMaxConcurrentDownloads  = 32
	fsDownloadReadSlotTimeout = 2 * time.Second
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
	s.failAllFSResumeWaiters()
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

func (s *liveSession) acquireFSReadSlot(ctx context.Context, timeout time.Duration) bool {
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
	}
	if timeout <= 0 {
		return false
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case sem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	case <-s.done:
		return false
	case <-timer.C:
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
		case filetransfer.FSMsgPatch:
			s.handleFSPatch(req)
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
		Type:         filetransfer.FSMsgHello,
		RequestID:    requestID,
		OK:           true,
		Path:         initialPath,
		Platform:     runtime.GOOS,
		DeviceName:   name,
		Separator:    string(filepath.Separator),
		HomeDir:      homeDir,
		DownloadDir:  dlDir,
		Roots:        roots,
		Capabilities: filetransfer.DefaultFSCapabilities(),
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
		} else if replyType == filetransfer.FSMsgResumeQuery {
			replyType = filetransfer.FSMsgResumeAck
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
	case filetransfer.FSMsgMkdir, filetransfer.FSMsgRename, filetransfer.FSMsgPatch, filetransfer.FSMsgDelete:
		perms := s.currentPermissions()
		if !s.filesOnly && perms.Screen && !perms.Mouse && !perms.Keyboard && !perms.Terminal {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      req.Type,
				RequestID: req.RequestID,
				Path:      req.Path,
				OK:        false,
				Error:     "File mutations are disabled in view-only desktop sessions.",
				ErrorCode: string(protocol.ErrorCodePolicyBlocked),
			})
			return
		}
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
	case filetransfer.FSMsgStat:
		if !s.tryAcquireFSReadSlot() {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgStat,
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
			s.handleFSStat(req)
		}()
	case filetransfer.FSMsgSearch:
		if !s.tryAcquireFSReadSlot() {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgSearch,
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
			s.handleFSSearch(req)
		}()
	case filetransfer.FSMsgHello, filetransfer.FSMsgRoots:
		if req.Type == filetransfer.FSMsgHello && len(req.Capabilities) > 0 {
			s.setFSRemoteCaps(req.Capabilities)
		}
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
	case filetransfer.FSMsgResumeQuery:
		if !s.tryAcquireFSReadSlot() {
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:       filetransfer.FSMsgResumeAck,
				RequestID:  req.RequestID,
				TransferID: req.TransferID,
				OK:         false,
				Error:      "too many concurrent file requests",
				ErrorCode:  "too_many_requests",
			})
			return
		}
		go func() {
			defer s.releaseFSReadSlot()
			s.handleFSResumeQuery(req)
		}()
	case filetransfer.FSMsgResumeAck:
		s.handleFSResumeAck(req)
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
		if dst := strings.TrimSpace(req.NewPath); dst != "" && strings.TrimSpace(req.Name) == "" {
			var merr error
			newPath, merr = filetransfer.MoveHostPath(req.Path, dst, homeDir)
			return merr
		}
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
			NewPath:   req.NewPath,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	s.addHostAudit("file", fmt.Sprintf("重命名 %s → %s", req.Path, newPath))
	if s.isMCPController() {
		s.recordMCPAuditWithDetail("file", "", fmt.Sprintf("Moved/renamed %s -> %s", req.Path, newPath), false)
	}
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgRename,
		RequestID: req.RequestID,
		Path:      req.Path,
		NewPath:   newPath,
		OK:        true,
	})
}

func (s *liveSession) handleFSStat(req filetransfer.FSMessage) {
	var res filetransfer.StatResult
	err := winlock.WithActiveConsoleUserFS(func() error {
		var sErr error
		res, sErr = filetransfer.StatHostPath(req.Path, true)
		return sErr
	})
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgStat,
			RequestID: req.RequestID,
			Path:      req.Path,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	entryCopy := res.Entry
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgStat,
		RequestID: req.RequestID,
		Path:      res.Entry.Path,
		Entry:     &entryCopy,
		SHA256:    res.SHA256,
		OK:        true,
	})
}

func (s *liveSession) handleFSSearch(req filetransfer.FSMessage) {
	ctx, cancel := context.WithTimeout(s.sessionContext(), 10*time.Second)
	defer cancel()
	var (
		entries []filetransfer.FSEntry
		err     error
	)
	if wErr := winlock.WithActiveConsoleUserFS(func() error {
		entries, _, err = filetransfer.SearchHostFiles(ctx, req.Path, req.Query, req.MaxResults)
		return err
	}); wErr != nil && err == nil {
		err = wErr
	}
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgSearch,
			RequestID: req.RequestID,
			Path:      req.Path,
			Query:     req.Query,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	// Cap entries to fit safely inside a single 52 KiB FSMessage frame.
	reply := filetransfer.FSMessage{
		Type:      filetransfer.FSMsgSearch,
		RequestID: req.RequestID,
		Path:      req.Path,
		Query:     req.Query,
		Entries:   entries,
		OK:        true,
	}
	for len(reply.Entries) > 0 {
		raw, mErr := filetransfer.EncodeFSMessage(reply)
		if mErr == nil && len(raw) <= filetransfer.MaxFSFrameBytes {
			break
		}
		reply.Entries = reply.Entries[:len(reply.Entries)*3/4]
	}
	_ = s.sendFSMessage(reply)
}

func (s *liveSession) handleFSPatch(req filetransfer.FSMessage) {
	var (
		stat    filetransfer.StatResult
		matches int
		err     error
	)
	if wErr := winlock.WithActiveConsoleUserFS(func() error {
		stat, matches, err = filetransfer.PatchTextFile(req.Path, req.OldText, req.NewText, req.ReplaceAll)
		return err
	}); wErr != nil && err == nil {
		err = wErr
	}
	if err != nil {
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:      filetransfer.FSMsgPatch,
			RequestID: req.RequestID,
			Path:      req.Path,
			OK:        false,
			Error:     err.Error(),
		})
		return
	}
	s.addHostAudit("file", fmt.Sprintf("修补远端文本文件 %s（%d 处）", stat.Entry.Path, matches))
	if s.isMCPController() {
		s.recordMCPAuditWithDetail("file", "", fmt.Sprintf("Patched text file %s (%d matches)", stat.Entry.Path, matches), false)
	}
	entryCopy := stat.Entry
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgPatch,
		RequestID: req.RequestID,
		Path:      stat.Entry.Path,
		Entry:     &entryCopy,
		Matches:   matches,
		SHA256:    stat.SHA256,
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
	if s.isMCPController() {
		if !req.Confirm {
			s.recordMCPAuditWithDetail("guardrail", "files", "Guardrail blocked unconfirmed file delete request", true)
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgDelete,
				RequestID: req.RequestID,
				OK:        false,
				Error:     "Destructive file deletion from MCP requires explicit confirm=true.",
				ErrorCode: string(protocol.ErrorCodePolicyBlocked),
			})
			return
		}
		if pol := s.loadSessionMCPGuardrailPolicy(); !pol.EffectiveAllowDestructiveFS() {
			s.recordMCPAuditWithDetail("guardrail", "files", "Guardrail blocked file delete (AllowDestructiveFS disabled)", true)
			_ = s.sendFSMessage(filetransfer.FSMessage{
				Type:      filetransfer.FSMsgDelete,
				RequestID: req.RequestID,
				OK:        false,
				Error:     "File deletion is disabled by host AI guardrail policy.",
				ErrorCode: string(protocol.ErrorCodePolicyBlocked),
			})
			return
		}
	}
	err = winlock.WithActiveConsoleUserFS(func() error {
		if s.isMCPController() || req.UseTrash {
			for _, p := range req.Paths {
				if _, derr := filetransfer.SafeDeleteHostPath(p, homeDir, req.UseTrash); derr != nil {
					return derr
				}
			}
			return nil
		}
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
	if s.isMCPController() {
		s.recordMCPAuditWithDetail("file", "", fmt.Sprintf("Deleted %d remote item(s) (use_trash=%v)", len(req.Paths), req.UseTrash), false)
	}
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
			ErrorCode:  "resume_conflict",
		})
		return
	}
	if len(s.fsDownloadCancels) >= fsMaxConcurrentDownloads {
		s.fsDownloadMu.Unlock()
		dlCancel()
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

	go func() {
		if !s.acquireFSReadSlot(dlCtx, fsDownloadReadSlotTimeout) {
			cleanupHandle()
			if dlCtx.Err() == nil && s.filesReady.Load() {
				_ = s.sendFSMessage(filetransfer.FSMessage{
					Type:       filetransfer.FSMsgDownloadAck,
					RequestID:  req.RequestID,
					TransferID: transferID,
					OK:         false,
					Error:      "too many concurrent file requests",
					ErrorCode:  "too_many_requests",
				})
			}
			return
		}
		var releaseWalkOnce sync.Once
		releaseWalkSlot := func() {
			releaseWalkOnce.Do(func() {
				s.releaseFSReadSlot()
			})
		}
		defer releaseWalkSlot()
		s.runFSDownload(req, transferID, dc, dlCtx, cleanupHandle, releaseWalkSlot)
	}()
}

func classifyFSDownloadError(err error) (errCode string, recoverable bool) {
	switch {
	case errors.Is(err, filetransfer.ErrResumeConflict):
		return "resume_conflict", true
	case errors.Is(err, filetransfer.ErrResumeProbeTransient):
		return "resume_probe_transient", true
	case errors.Is(err, filetransfer.ErrInsufficientDiskSpace):
		return "insufficient_disk_space", true
	default:
		return string(protocol.ErrorCodeFileTransfer), false
	}
}

func (s *liveSession) runFSDownload(req filetransfer.FSMessage, transferID string, dc *webrtc.DataChannel, dlCtx context.Context, cleanupHandle func(), releaseWalkSlot func()) {
	defer cleanupHandle()

	var items []filetransfer.TransferItem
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
		maxFileLimit := filetransfer.MaxFileSize
		maxBatchLimit := filetransfer.MaxFolderTransferBytes
		if !s.peerHasFSCap(filetransfer.FSCapLargeFiles) {
			maxFileLimit = filetransfer.LegacyMaxFileSize
			maxBatchLimit = filetransfer.LegacyMaxFolderTransferBytes
		}
		var cerr error
		items, _, cerr = filetransfer.CollectTransferItemsWithLimits(dlCtx, req.Paths, maxFileLimit, maxBatchLimit)
		return cerr
	})
	// Release the fsReadSem slot as soon as directory collection completes so
	// long-running streaming downloads never starve FSMsgList/FSMsgResumeQuery.
	if releaseWalkSlot != nil {
		releaseWalkSlot()
	}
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

	skipRelSet := make(map[string]struct{}, len(req.SkipRelPaths))
	for _, rawSkip := range req.SkipRelPaths {
		if safeRel, serr := filetransfer.SafeRelPath(rawSkip); serr == nil {
			skipRelSet[safeRel] = struct{}{}
		}
	}

	var fileItems []filetransfer.TransferItem
	var emptyDirs []string
	var remainingBytes int64
	for _, it := range items {
		if it.IsDir {
			emptyDirs = append(emptyDirs, it.RelPath)
			continue
		}
		if _, skip := skipRelSet[it.RelPath]; skip {
			continue
		}
		fileItems = append(fileItems, it)
		remainingBytes += it.Size
	}

	if err := s.sendFSMessage(filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownloadAck,
		RequestID:  req.RequestID,
		TransferID: transferID,
		OK:         true,
		FileCount:  len(fileItems),
		TotalBytes: remainingBytes,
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

	failDownload := func(errCode string, recoverable bool, errMsg string) {
		if errCode == "" {
			errCode = string(protocol.ErrorCodeFileTransfer)
		}
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgDownloadAck,
			RequestID:  req.RequestID,
			TransferID: transferID,
			OK:         false,
			Error:      errMsg,
			ErrorCode:  errCode,
		})
		if !recoverable {
			s.sendControlError(protocol.ErrorCodeFileTransfer, errMsg)
		}
	}

	for _, item := range fileItems {
		select {
		case <-combinedDone:
			return
		default:
		}
		if !s.currentPermissions().Files {
			failDownload(string(protocol.ErrorCodeFileTransfer), false, "File transfer is disabled on the remote device.")
			return
		}
		opened, sendErr := s.openUserFileSafe(item.LocalPath)
		if sendErr == nil {
			displayName := filepath.Base(item.LocalPath)
			var sendOpts filetransfer.SendOptions
			sendOpts, sendErr = s.prepareDownloadSendOptions(dlCtx, opened, transferID, displayName, item.RelPath)
			if sendErr == nil {
				_, sendErr = filetransfer.SendOpenedFileWithOptions(
					combinedDone,
					opened,
					displayName,
					dc.Send,
					dc.BufferedAmount,
					nil,
					sendOpts,
				)
			}
			_ = opened.Close()
		}
		if sendErr != nil {
			if dlCtx.Err() != nil || !s.filesReady.Load() {
				return
			}
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("remote download file failed", "path", item.LocalPath, "transfer_id", transferID, "err", sendErr)
			}
			errCode, recoverable := classifyFSDownloadError(sendErr)
			failDownload(errCode, recoverable, fmt.Sprintf("Download %s failed: %v", item.RelPath, sendErr))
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
