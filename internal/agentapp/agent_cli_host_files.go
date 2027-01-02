package agentapp

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const agentMaxHostBrowseEntries = 240

func (s *liveSession) resolveHostUserHomeDir() string {
	if s != nil && s.agent != nil && strings.TrimSpace(s.agent.agentNativeHome) != "" {
		return strings.TrimSpace(s.agent.agentNativeHome)
	}
	if winlock.IsRunningAsSystem() {
		if h, err := winlock.ActiveConsoleUserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
			return strings.TrimSpace(h)
		}
	}
	h, _ := os.UserHomeDir()
	return strings.TrimSpace(h)
}

func (s *liveSession) handleAgentHostBrowse(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}

	reqPath := strings.TrimSpace(msg.Path)
	wantAllDisks := strings.EqualFold(strings.TrimSpace(msg.Query), "all_disks")

	if !s.isOwnerSession() {
		s.handleGuestHostBrowse(msg.RequestID, policy, realCwd, reqPath)
		return
	}

	homeDir := s.resolveHostUserHomeDir()
	downloadDir := ""
	if homeDir != "" {
		downloadDir = filepath.Join(homeDir, "Downloads")
	}
	targetPath := reqPath
	if targetPath == "" && !wantAllDisks {
		targetPath = realCwd
	}

	var (
		fsRoots    []filetransfer.FSRoot
		resolved   string
		parentPath string
		fsEntries  []filetransfer.FSEntry
		listErr    error
	)
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		fsRoots = filetransfer.ListRoots(homeDir, downloadDir)
		resolved, parentPath, fsEntries, listErr = filetransfer.ListDir(targetPath, homeDir, downloadDir)
		return nil
	})
	if listErr != nil {
		s.sendAgentError(msg.RequestID, "", "", "browse_failed", listErr.Error())
		return
	}

	roots := make([]protocol.AgentHostRoot, 0, len(fsRoots)+1)
	if realCwd != "" {
		roots = append(roots, protocol.AgentHostRoot{
			ID:    "workspace",
			Label: "Workspace",
			Path:  realCwd,
			Kind:  "workspace",
		})
	}
	for _, r := range fsRoots {
		if r.Path != "" && agentPathsEqual(r.Path, realCwd) {
			continue
		}
		roots = append(roots, protocol.AgentHostRoot{
			ID:    r.ID,
			Label: r.Label,
			Path:  r.Path,
			Kind:  r.Kind,
		})
	}

	entries, truncated := convertFSEntriesToAgentHostEntries(fsEntries)
	reply := protocol.AgentMessage{
		Type:        protocol.AgentMsgHostBrowseResult,
		RequestID:   msg.RequestID,
		Cwd:         realCwd,
		Path:        resolved,
		ParentPath:  parentPath,
		HostRoots:   roots,
		HostEntries: entries,
		Truncated:   truncated,
	}
	fitHostBrowseReplyToFrame(&reply)
	s.sendAgentMsg(reply)
}

func (s *liveSession) handleGuestHostBrowse(reqID string, policy agentcli.Policy, realCwd, reqPath string) {
	target := strings.TrimSpace(reqPath)
	if target == "" {
		target = realCwd
	}
	realTarget, err := agentcli.ValidateWorkspaceDir(target, policy.AllowedRoots)
	if err != nil {
		s.sendAgentError(reqID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	var (
		dirEntries []os.DirEntry
		readErr    error
	)
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		dirEntries, readErr = os.ReadDir(realTarget)
		return nil
	})
	if readErr != nil {
		s.sendAgentError(reqID, "", "", "browse_failed", readErr.Error())
		return
	}
	fsEntries := make([]filetransfer.FSEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if name == agentcli.AttachmentsDirName {
			continue
		}
		fullPath := filepath.Join(realTarget, name)
		info, infoErr := de.Info()
		if infoErr != nil || info == nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		var size int64
		if !info.IsDir() {
			size = info.Size()
		}
		fsEntries = append(fsEntries, filetransfer.FSEntry{
			Name:    name,
			Path:    fullPath,
			IsDir:   info.IsDir(),
			Size:    size,
			ModTime: info.ModTime().Unix(),
			Hidden:  strings.HasPrefix(name, "."),
		})
	}
	sort.Slice(fsEntries, func(i, j int) bool {
		if fsEntries[i].IsDir != fsEntries[j].IsDir {
			return fsEntries[i].IsDir
		}
		return strings.ToLower(fsEntries[i].Name) < strings.ToLower(fsEntries[j].Name)
	})
	roots := make([]protocol.AgentHostRoot, 0, len(policy.AllowedRoots))
	for i, r := range policy.AllowedRoots {
		lbl := filepath.Base(r)
		if lbl == "" || lbl == "." || lbl == string(filepath.Separator) {
			lbl = r
		}
		kind := "quick"
		id := fmt.Sprintf("root_%d", i)
		if agentPathsEqual(r, realCwd) {
			kind = "workspace"
			id = "workspace"
			lbl = "Workspace"
		}
		roots = append(roots, protocol.AgentHostRoot{ID: id, Label: lbl, Path: r, Kind: kind})
	}
	parent := ""
	candParent := filepath.Dir(realTarget)
	if candParent != realTarget {
		if _, pErr := agentcli.ValidateWorkspaceDir(candParent, policy.AllowedRoots); pErr == nil {
			parent = candParent
		}
	}
	entries, truncated := convertFSEntriesToAgentHostEntries(fsEntries)
	reply := protocol.AgentMessage{
		Type:        protocol.AgentMsgHostBrowseResult,
		RequestID:   reqID,
		Cwd:         realCwd,
		Path:        realTarget,
		ParentPath:  parent,
		HostRoots:   roots,
		HostEntries: entries,
		Truncated:   truncated,
	}
	fitHostBrowseReplyToFrame(&reply)
	s.sendAgentMsg(reply)
}

func convertFSEntriesToAgentHostEntries(raw []filetransfer.FSEntry) ([]protocol.AgentHostEntry, bool) {
	truncated := false
	limit := len(raw)
	if limit > agentMaxHostBrowseEntries {
		limit = agentMaxHostBrowseEntries
		truncated = true
	}
	out := make([]protocol.AgentHostEntry, 0, limit)
	for _, e := range raw {
		if e.Name == agentcli.AttachmentsDirName {
			continue
		}
		if len(out) >= agentMaxHostBrowseEntries {
			truncated = true
			break
		}
		isImg := !e.IsDir && agentcli.IsImageAttachment(e.Name, "")
		out = append(out, protocol.AgentHostEntry{
			Name:    e.Name,
			Path:    e.Path,
			IsDir:   e.IsDir,
			Size:    e.Size,
			ModTime: e.ModTime,
			IsImage: isImg,
			Hidden:  e.Hidden,
		})
	}
	return out, truncated
}

func fitHostBrowseReplyToFrame(msg *protocol.AgentMessage) {
	if msg == nil {
		return
	}
	for len(msg.HostEntries) > 0 {
		if _, err := protocol.MarshalAgentMessage(*msg); err == nil {
			return
		}
		nextLen := len(msg.HostEntries) * 3 / 4
		if nextLen == len(msg.HostEntries) {
			nextLen--
		}
		msg.HostEntries = msg.HostEntries[:nextLen]
		msg.Truncated = true
	}
}

func (s *liveSession) handleAgentAttachHostFile(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	if uploadID == "" {
		uploadID = "host-" + protocol.NewID()[:12]
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentUploadError(msg.RequestID, uploadID, agentCLIErrorCode(err), err.Error())
		return
	}

	cleanedPath, err := filetransfer.ValidateAbsoluteHostPath(msg.Path)
	if err != nil {
		s.sendAgentUploadError(msg.RequestID, uploadID, "invalid_path", err.Error())
		return
	}
	if !s.isOwnerSession() {
		if _, pErr := agentcli.ValidateWorkspaceDir(filepath.Dir(cleanedPath), policy.AllowedRoots); pErr != nil {
			s.sendAgentUploadError(msg.RequestID, uploadID, "workspace_not_allowed", "non-owner sessions may only attach files inside allowed workspaces")
			return
		}
	}

	var (
		realFile string
		fileSize int64
		fileName string
		mimeType string
		isImg    bool
		statInfo os.FileInfo
		statErr  error
	)
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		if err := winlock.RejectReparsePointPath(cleanedPath); err != nil {
			statErr = err
			return nil
		}
		info, err := os.Lstat(cleanedPath)
		if err != nil {
			statErr = err
			return nil
		}
		if info.IsDir() {
			statErr = errors.New("folders cannot be attached directly")
			return nil
		}
		if !info.Mode().IsRegular() {
			statErr = errors.New("only regular files can be attached")
			return nil
		}
		if info.Size() > protocol.AgentMaxAttachmentBytes {
			statErr = fmt.Errorf("attachment exceeds maximum size (%d bytes)", protocol.AgentMaxAttachmentBytes)
			return nil
		}
		resolved, err := filepath.EvalSymlinks(cleanedPath)
		if err != nil {
			resolved = cleanedPath
		}
		realFile = filepath.Clean(resolved)
		statInfo = info
		fileSize = info.Size()
		fileName = filepath.Base(realFile)
		mimeType = strings.TrimSpace(mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName))))
		if idx := strings.IndexByte(mimeType, ';'); idx >= 0 {
			mimeType = strings.TrimSpace(mimeType[:idx])
		}
		isImg = agentcli.IsImageAttachment(fileName, mimeType)
		return nil
	})
	if statErr != nil {
		code := "upload_failed"
		if errors.Is(statErr, os.ErrNotExist) {
			code = "file_not_found"
		} else if strings.Contains(statErr.Error(), "maximum size") {
			code = "attachment_too_large"
		} else if strings.Contains(statErr.Error(), "folders cannot") || strings.Contains(statErr.Error(), "only regular files") {
			code = "invalid_path"
		}
		s.sendAgentUploadError(msg.RequestID, uploadID, code, statErr.Error())
		return
	}

	if !s.isOwnerSession() {
		parentDir := filepath.Dir(realFile)
		if _, pErr := agentcli.ValidateWorkspaceDir(parentDir, policy.AllowedRoots); pErr != nil {
			s.sendAgentUploadError(msg.RequestID, uploadID, "workspace_not_allowed", "non-owner sessions may only attach files inside allowed workspaces")
			return
		}
	}

	store := s.ensureAgentUploads()
	store.mu.Lock()
	if _, dup := store.staged[uploadID]; dup {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_exists", "upload_id is already staged")
		return
	}
	if len(store.staged)+len(store.inFlight) >= agentMaxStagedFilesPerSess {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_limit", "too many staged attachments in this session")
		return
	}
	store.mu.Unlock()

	// If the host file already lives inside the active workspace, stage a direct
	// reference without copying or ever deleting the user's real file.
	if relPath, inside := relativePathWithinWorkspace(realCwd, realFile); inside {
		staged := agentcli.StagedAttachment{
			ID:       uploadID,
			Name:     fileName,
			MimeType: mimeType,
			Size:     fileSize,
			IsImage:  isImg,
			AbsPath:  realFile,
			RelPath:  relPath,
		}
		store.mu.Lock()
		if s.isAgentClosed() {
			store.mu.Unlock()
			return
		}
		store.staged[uploadID] = stagedAgentUpload{cwd: realCwd, att: staged, notOwned: true}
		store.mu.Unlock()
		s.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgUploadAck,
			RequestID: msg.RequestID,
			UploadID:  uploadID,
			Attachment: &protocol.AgentAttachment{
				ID:       staged.ID,
				Name:     staged.Name,
				MimeType: staged.MimeType,
				Size:     staged.Size,
				IsImage:  staged.IsImage,
				RelPath:  staged.RelPath,
			},
		})
		return
	}

	// File is outside the active workspace (e.g. Desktop or Downloads on the host):
	// copy locally on the host into .deskpeer-attachments so sandboxed CLIs can
	// read it directly with zero WebRTC upload traffic and zero risk to original.
	store.mu.Lock()
	if store.reservedBytesLocked()+fileSize > agentMaxStagedBytesPerSess {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_limit", "session attachment storage quota exceeded")
		return
	}
	store.mu.Unlock()

	safeName := agentcli.SanitizeAttachmentName(fileName)
	diskName := shortUploadPrefix(uploadID) + "_" + safeName
	relPath := filepath.ToSlash(filepath.Join(agentcli.AttachmentsDirName, diskName))
	attDir := filepath.Join(realCwd, agentcli.AttachmentsDirName)
	absPath := filepath.Join(attDir, diskName)

	var copied int64
	copyErr := agentcli.WithActiveConsoleUserFS(func() error {
		if err := ensureSafeAttachmentsDir(realCwd, attDir); err != nil {
			return err
		}
		if err := winlock.RejectReparsePointPath(absPath); err != nil {
			return err
		}
		src, err := os.Open(realFile)
		if err != nil {
			return err
		}
		defer src.Close()
		if statInfo != nil {
			fInfo, fErr := src.Stat()
			if fErr != nil || !fInfo.Mode().IsRegular() || !os.SameFile(statInfo, fInfo) {
				return errors.New("source file changed during attachment staging")
			}
		}
		dst, err := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(dst, io.LimitReader(src, protocol.AgentMaxAttachmentBytes+1))
		closeErr := dst.Close()
		if err != nil {
			_ = os.Remove(absPath)
			return err
		}
		if closeErr != nil {
			_ = os.Remove(absPath)
			return closeErr
		}
		if n > protocol.AgentMaxAttachmentBytes {
			_ = os.Remove(absPath)
			return fmt.Errorf("attachment exceeds maximum size (%d bytes)", protocol.AgentMaxAttachmentBytes)
		}
		copied = n
		return nil
	})
	if copyErr != nil {
		code := "upload_failed"
		if strings.Contains(copyErr.Error(), "maximum size") {
			code = "attachment_too_large"
		}
		s.sendAgentUploadError(msg.RequestID, uploadID, code, copyErr.Error())
		return
	}

	staged := agentcli.StagedAttachment{
		ID:       uploadID,
		Name:     safeName,
		MimeType: mimeType,
		Size:     copied,
		IsImage:  isImg,
		AbsPath:  absPath,
		RelPath:  relPath,
	}
	store.mu.Lock()
	if s.isAgentClosed() {
		store.mu.Unlock()
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(absPath) })
		return
	}
	store.staged[uploadID] = stagedAgentUpload{cwd: realCwd, att: staged}
	store.totalBytes += staged.Size
	store.dirsTouched[attDir] = struct{}{}
	store.mu.Unlock()

	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadAck,
		RequestID: msg.RequestID,
		UploadID:  uploadID,
		Attachment: &protocol.AgentAttachment{
			ID:       staged.ID,
			Name:     staged.Name,
			MimeType: staged.MimeType,
			Size:     staged.Size,
			IsImage:  staged.IsImage,
			RelPath:  staged.RelPath,
		},
	})
}

func relativePathWithinWorkspace(realCwd, realFile string) (string, bool) {
	cw := filepath.Clean(strings.TrimSpace(realCwd))
	fp := filepath.Clean(strings.TrimSpace(realFile))
	if cw == "" || fp == "" {
		return "", false
	}
	if rc, err := filepath.EvalSymlinks(cw); err == nil {
		cw = filepath.Clean(rc)
	}
	if rf, err := filepath.EvalSymlinks(fp); err == nil {
		fp = filepath.Clean(rf)
	}
	if runtime.GOOS == "windows" {
		if len(cw) < 2 || len(fp) < 2 || !strings.EqualFold(cw[:2], fp[:2]) {
			return "", false
		}
		lowerCW := strings.ToLower(cw)
		lowerFP := strings.ToLower(fp)
		prefix := lowerCW
		if !strings.HasSuffix(prefix, `\`) {
			prefix += `\`
		}
		if !strings.HasPrefix(lowerFP, prefix) {
			return "", false
		}
		rel := fp[len(prefix):]
		if rel == "" {
			return "", false
		}
		return filepath.ToSlash(rel), true
	}
	rel, err := filepath.Rel(cw, fp)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
