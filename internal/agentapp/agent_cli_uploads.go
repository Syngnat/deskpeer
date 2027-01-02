package agentapp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

var errUploadTargetExists = errors.New("upload target already exists")

const (
	agentMaxConcurrentUploads  = 4
	agentMaxStagedFilesPerSess = 24
	agentMaxStagedBytesPerSess = 64 * 1024 * 1024
)

type activeAgentUpload struct {
	id           string
	cwd          string
	name         string
	mimeType     string
	expectedSize int64
	written      int64
	isImage      bool
	absPath      string
	relPath      string
	file         *os.File
	hasher       hash.Hash
}

type stagedAgentUpload struct {
	cwd      string
	att      agentcli.StagedAttachment
	notOwned bool // true when referencing an existing workspace file directly (never delete on cleanup)
}

type agentUploadStore struct {
	mu          sync.Mutex
	inFlight    map[string]*activeAgentUpload
	staged      map[string]stagedAgentUpload
	totalBytes  int64
	dirsTouched map[string]struct{}
}

func newAgentUploadStore() *agentUploadStore {
	return &agentUploadStore{
		inFlight:    make(map[string]*activeAgentUpload),
		staged:      make(map[string]stagedAgentUpload),
		dirsTouched: make(map[string]struct{}),
	}
}

func (s *liveSession) ensureAgentUploads() *agentUploadStore {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentUploads == nil {
		s.agentUploads = newAgentUploadStore()
	}
	return s.agentUploads
}

func (s *liveSession) sendAgentUploadError(reqID, uploadID, code, errText string) {
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: reqID,
		UploadID:  strings.TrimSpace(uploadID),
		ErrorCode: code,
		Error:     errText,
	})
}

func (store *agentUploadStore) reservedBytesLocked() int64 {
	total := store.totalBytes
	for _, up := range store.inFlight {
		if up != nil && up.expectedSize > 0 {
			total += up.expectedSize
		}
	}
	return total
}

func (store *agentUploadStore) hasTargetPathLocked(absPath string) bool {
	if store == nil || strings.TrimSpace(absPath) == "" {
		return false
	}
	for _, up := range store.inFlight {
		if up != nil && agentPathsEqual(up.absPath, absPath) {
			return true
		}
	}
	for _, st := range store.staged {
		if st.att.AbsPath != "" && agentPathsEqual(st.att.AbsPath, absPath) {
			return true
		}
	}
	return false
}

func (s *liveSession) handleAgentUploadStart(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		s.sendAgentUploadError(msg.RequestID, uploadID, "policy_error", err.Error())
		return
	}
	if !policy.Enabled {
		s.stopActiveAgentWorkload()
		s.sendAgentUploadError(msg.RequestID, uploadID, "disabled", "Remote Agent CLI mode is disabled on this device.")
		return
	}
	if s.isExternalController() && !policy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		s.sendAgentUploadError(msg.RequestID, uploadID, "disabled", "External guest access to Agent CLI is disabled on this device.")
		return
	}
	cwd := strings.TrimSpace(msg.Cwd)
	if cwd == "" && len(policy.AllowedRoots) > 0 {
		cwd = policy.AllowedRoots[0]
	}
	realCwd, err := agentcli.ValidateWorkspaceDir(cwd, policy.AllowedRoots)
	if err != nil {
		s.sendAgentUploadError(msg.RequestID, uploadID, agentCLIErrorCode(err), err.Error())
		return
	}
	if msg.Size < 0 || msg.Size > protocol.AgentMaxAttachmentBytes {
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_too_large", fmt.Sprintf("attachment exceeds maximum size (%d bytes)", protocol.AgentMaxAttachmentBytes))
		return
	}

	safeName := agentcli.SanitizeAttachmentName(msg.FileName)
	shortPrefix := shortUploadPrefix(uploadID)
	diskName := shortPrefix + "_" + safeName
	relPath := filepath.ToSlash(filepath.Join(agentcli.AttachmentsDirName, diskName))
	attDir := filepath.Join(realCwd, agentcli.AttachmentsDirName)
	absPath := filepath.Join(attDir, diskName)

	store := s.ensureAgentUploads()
	store.mu.Lock()
	if _, dup := store.inFlight[uploadID]; dup {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_exists", "upload_id is already in progress")
		return
	}
	if _, dup := store.staged[uploadID]; dup {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_exists", "upload_id is already staged")
		return
	}
	if store.hasTargetPathLocked(absPath) {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_exists", "upload target path is already staged or in progress")
		return
	}
	if len(store.inFlight) >= agentMaxConcurrentUploads {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "too_many_requests", "too many concurrent attachment uploads")
		return
	}
	if len(store.staged)+len(store.inFlight) >= agentMaxStagedFilesPerSess {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_limit", "too many staged attachments in this session")
		return
	}
	if store.reservedBytesLocked()+msg.Size > agentMaxStagedBytesPerSess {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_limit", "session attachment storage quota exceeded")
		return
	}
	store.mu.Unlock()

	var f *os.File
	fsErr := agentcli.WithActiveConsoleUserFS(func() error {
		if err := ensureSafeAttachmentsDir(realCwd, attDir); err != nil {
			return err
		}
		if err := winlock.RejectReparsePointPath(absPath); err != nil {
			return err
		}
		if _, lErr := os.Lstat(absPath); lErr == nil {
			return errUploadTargetExists
		} else if !errors.Is(lErr, os.ErrNotExist) {
			return lErr
		}
		opened, oErr := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if oErr != nil {
			if errors.Is(oErr, os.ErrExist) {
				return errUploadTargetExists
			}
			return oErr
		}
		f = opened
		return nil
	})
	if fsErr != nil {
		code := "upload_failed"
		if errors.Is(fsErr, errUploadTargetExists) {
			code = "upload_exists"
		}
		s.sendAgentUploadError(msg.RequestID, uploadID, code, fsErr.Error())
		return
	}

	store.mu.Lock()
	if s.isAgentClosed() {
		store.mu.Unlock()
		_ = f.Close()
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(absPath) })
		return
	}
	if _, dup := store.inFlight[uploadID]; dup {
		store.mu.Unlock()
		_ = f.Close()
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(absPath) })
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_exists", "upload_id is already in progress")
		return
	}
	if len(store.inFlight) >= agentMaxConcurrentUploads ||
		len(store.staged)+len(store.inFlight) >= agentMaxStagedFilesPerSess ||
		store.reservedBytesLocked()+msg.Size > agentMaxStagedBytesPerSess {
		store.mu.Unlock()
		_ = f.Close()
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(absPath) })
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_limit", "session attachment storage quota exceeded")
		return
	}
	store.inFlight[uploadID] = &activeAgentUpload{
		id:           uploadID,
		cwd:          realCwd,
		name:         safeName,
		mimeType:     strings.TrimSpace(msg.MimeType),
		expectedSize: msg.Size,
		isImage:      agentcli.IsImageAttachment(safeName, msg.MimeType),
		absPath:      absPath,
		relPath:      relPath,
		file:         f,
		hasher:       sha256.New(),
	}
	store.dirsTouched[attDir] = struct{}{}
	store.mu.Unlock()
}

func (s *liveSession) handleAgentUploadChunk(msg protocol.AgentMessage) {
	if s == nil || s.isAgentClosed() {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	raw, err := protocol.DecodeAgentUploadData(msg.Data)
	if err != nil {
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", err.Error())
		return
	}
	store := s.ensureAgentUploads()
	store.mu.Lock()
	up := store.inFlight[uploadID]
	if up == nil {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_not_found", "upload session not found")
		return
	}
	if msg.Offset != up.written {
		delete(store.inFlight, uploadID)
		store.mu.Unlock()
		abortActiveUpload(up)
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", fmt.Sprintf("chunk offset mismatch: got %d, want %d", msg.Offset, up.written))
		return
	}
	if up.written+int64(len(raw)) > up.expectedSize || up.written+int64(len(raw)) > protocol.AgentMaxAttachmentBytes {
		delete(store.inFlight, uploadID)
		store.mu.Unlock()
		abortActiveUpload(up)
		s.sendAgentUploadError(msg.RequestID, uploadID, "attachment_too_large", "uploaded bytes exceed declared attachment size")
		return
	}
	if len(raw) > 0 {
		if _, wErr := up.file.Write(raw); wErr != nil {
			delete(store.inFlight, uploadID)
			store.mu.Unlock()
			abortActiveUpload(up)
			s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", wErr.Error())
			return
		}
		_, _ = up.hasher.Write(raw)
		up.written += int64(len(raw))
	}
	store.mu.Unlock()
}

func (s *liveSession) handleAgentUploadFinish(msg protocol.AgentMessage) {
	if s == nil || s.isAgentClosed() {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	store := s.ensureAgentUploads()
	store.mu.Lock()
	up := store.inFlight[uploadID]
	if up == nil {
		store.mu.Unlock()
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_not_found", "upload session not found")
		return
	}
	delete(store.inFlight, uploadID)
	store.mu.Unlock()

	closeErr := up.file.Close()
	if closeErr != nil {
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(up.absPath) })
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", closeErr.Error())
		return
	}
	if up.written != up.expectedSize {
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(up.absPath) })
		s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", fmt.Sprintf("incomplete upload: received %d of %d bytes", up.written, up.expectedSize))
		return
	}
	if wantHash := strings.ToLower(strings.TrimSpace(msg.Sha256)); wantHash != "" {
		gotHash := hex.EncodeToString(up.hasher.Sum(nil))
		if gotHash != wantHash {
			_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(up.absPath) })
			s.sendAgentUploadError(msg.RequestID, uploadID, "upload_failed", "attachment checksum mismatch")
			return
		}
	}

	staged := agentcli.StagedAttachment{
		ID:       up.id,
		Name:     up.name,
		MimeType: up.mimeType,
		Size:     up.written,
		IsImage:  up.isImage,
		AbsPath:  up.absPath,
		RelPath:  up.relPath,
	}
	store.mu.Lock()
	if s.isAgentClosed() {
		store.mu.Unlock()
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(up.absPath) })
		return
	}
	store.staged[up.id] = stagedAgentUpload{cwd: up.cwd, att: staged}
	store.totalBytes += up.written
	store.mu.Unlock()

	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadAck,
		RequestID: msg.RequestID,
		UploadID:  up.id,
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

func (s *liveSession) handleAgentUploadCancel(msg protocol.AgentMessage) {
	if s == nil {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	if uploadID == "" {
		return
	}
	store := s.ensureAgentUploads()
	store.mu.Lock()
	up := store.inFlight[uploadID]
	delete(store.inFlight, uploadID)
	st, hasStaged := store.staged[uploadID]
	if hasStaged {
		delete(store.staged, uploadID)
		if !st.notOwned {
			store.totalBytes -= st.att.Size
			if store.totalBytes < 0 {
				store.totalBytes = 0
			}
		}
	}
	store.mu.Unlock()

	if up != nil {
		abortActiveUpload(up)
	}
	if hasStaged && !st.notOwned && st.att.AbsPath != "" {
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(st.att.AbsPath) })
	}
}

func (s *liveSession) resolveStagedAttachments(ids []string, realCwd string) ([]agentcli.StagedAttachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	store := s.ensureAgentUploads()
	store.mu.Lock()
	defer store.mu.Unlock()
	out := make([]agentcli.StagedAttachment, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		entry, ok := store.staged[id]
		if !ok {
			return nil, fmt.Errorf("attachment %q not found or not finished uploading", id)
		}
		if !agentPathsEqual(entry.cwd, realCwd) {
			return nil, fmt.Errorf("attachment %q belongs to a different workspace", id)
		}
		out = append(out, entry.att)
	}
	return out, nil
}

func (s *liveSession) lookupStagedAttachment(id, realCwd string) (agentcli.StagedAttachment, bool) {
	store := s.ensureAgentUploads()
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.staged[strings.TrimSpace(id)]
	if !ok || !agentPathsEqual(entry.cwd, realCwd) {
		return agentcli.StagedAttachment{}, false
	}
	return entry.att, true
}

func (s *liveSession) mirrorAttachmentsIntoWorktree(src []agentcli.StagedAttachment, targetCwd string) ([]agentcli.StagedAttachment, error) {
	if len(src) == 0 || strings.TrimSpace(targetCwd) == "" {
		return src, nil
	}
	attDir := filepath.Join(targetCwd, agentcli.AttachmentsDirName)
	out := make([]agentcli.StagedAttachment, 0, len(src))
	if err := agentcli.WithActiveConsoleUserFS(func() error {
		if err := ensureSafeAttachmentsDir(targetCwd, attDir); err != nil {
			return err
		}
		for _, att := range src {
			if err := winlock.RejectReparsePointPath(att.AbsPath); err != nil {
				return fmt.Errorf("unsafe staged attachment %q: %w", att.Name, err)
			}
			fi, lErr := os.Lstat(att.AbsPath)
			if lErr != nil {
				return fmt.Errorf("stat staged attachment %q: %w", att.Name, lErr)
			}
			if !fi.Mode().IsRegular() {
				return fmt.Errorf("staged attachment %q is not a regular file", att.Name)
			}
			if fi.Size() > protocol.AgentMaxAttachmentBytes {
				return fmt.Errorf("staged attachment %q exceeds maximum size (%d bytes)", att.Name, protocol.AgentMaxAttachmentBytes)
			}
			srcFile, oErr := os.Open(att.AbsPath)
			if oErr != nil {
				return fmt.Errorf("open staged attachment %q: %w", att.Name, oErr)
			}
			fInfo, stErr := srcFile.Stat()
			if stErr != nil || !fInfo.Mode().IsRegular() || !os.SameFile(fi, fInfo) {
				_ = srcFile.Close()
				return fmt.Errorf("staged attachment %q changed during copy", att.Name)
			}
			raw, rErr := io.ReadAll(io.LimitReader(srcFile, protocol.AgentMaxAttachmentBytes+1))
			_ = srcFile.Close()
			if rErr != nil {
				return fmt.Errorf("read staged attachment %q: %w", att.Name, rErr)
			}
			if int64(len(raw)) > protocol.AgentMaxAttachmentBytes {
				return fmt.Errorf("staged attachment %q exceeds maximum size (%d bytes)", att.Name, protocol.AgentMaxAttachmentBytes)
			}
			diskName := filepath.Base(att.AbsPath)
			dstAbs := filepath.Join(attDir, diskName)
			if err := winlock.RejectReparsePointPath(dstAbs); err != nil {
				return err
			}
			if dstFI, dErr := os.Lstat(dstAbs); dErr == nil && dstFI.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to overwrite symlink worktree attachment %q", diskName)
			}
			if wErr := os.WriteFile(dstAbs, raw, 0o600); wErr != nil {
				return wErr
			}
			cp := att
			cp.AbsPath = dstAbs
			cp.RelPath = filepath.ToSlash(filepath.Join(agentcli.AttachmentsDirName, diskName))
			out = append(out, cp)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	store := s.ensureAgentUploads()
	store.mu.Lock()
	store.dirsTouched[attDir] = struct{}{}
	store.mu.Unlock()
	return out, nil
}

func (s *liveSession) stageGeneratedAttachment(realCwd, attID, fileName, mimeType string, raw []byte) (agentcli.StagedAttachment, error) {
	safeName := agentcli.SanitizeAttachmentName(fileName)
	diskName := shortUploadPrefix(attID) + "_" + safeName
	relPath := filepath.ToSlash(filepath.Join(agentcli.AttachmentsDirName, diskName))
	attDir := filepath.Join(realCwd, agentcli.AttachmentsDirName)
	absPath := filepath.Join(attDir, diskName)
	store := s.ensureAgentUploads()
	store.mu.Lock()
	if len(store.staged)+len(store.inFlight) >= agentMaxStagedFilesPerSess ||
		store.reservedBytesLocked()+int64(len(raw)) > agentMaxStagedBytesPerSess {
		store.mu.Unlock()
		return agentcli.StagedAttachment{}, errors.New("session attachment storage quota exceeded")
	}
	store.mu.Unlock()

	if err := agentcli.WithActiveConsoleUserFS(func() error {
		if err := ensureSafeAttachmentsDir(realCwd, attDir); err != nil {
			return err
		}
		if err := winlock.RejectReparsePointPath(absPath); err != nil {
			return err
		}
		return os.WriteFile(absPath, raw, 0o600)
	}); err != nil {
		return agentcli.StagedAttachment{}, err
	}
	staged := agentcli.StagedAttachment{
		ID:       attID,
		Name:     safeName,
		MimeType: mimeType,
		Size:     int64(len(raw)),
		IsImage:  agentcli.IsImageAttachment(safeName, mimeType),
		AbsPath:  absPath,
		RelPath:  relPath,
	}
	store.mu.Lock()
	store.staged[attID] = stagedAgentUpload{cwd: realCwd, att: staged}
	store.totalBytes += staged.Size
	store.dirsTouched[attDir] = struct{}{}
	store.mu.Unlock()
	return staged, nil
}

func (s *liveSession) cleanupAgentUploads() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	store := s.agentUploads
	s.agentUploads = nil
	s.agentMu.Unlock()
	if store == nil {
		return
	}
	store.mu.Lock()
	inFlight := make([]*activeAgentUpload, 0, len(store.inFlight))
	for _, up := range store.inFlight {
		inFlight = append(inFlight, up)
	}
	clear(store.inFlight)
	stagedItems := make([]stagedAgentUpload, 0, len(store.staged))
	for _, st := range store.staged {
		if !st.notOwned && st.att.AbsPath != "" {
			stagedItems = append(stagedItems, st)
		}
	}
	clear(store.staged)
	dirs := make([]string, 0, len(store.dirsTouched))
	for d := range store.dirsTouched {
		dirs = append(dirs, d)
	}
	clear(store.dirsTouched)
	store.totalBytes = 0
	store.mu.Unlock()

	for _, up := range inFlight {
		abortActiveUpload(up)
	}

	var mgr *agentTaskManager
	if s.isOwnerSession() && s.agent != nil {
		mgr = s.agent.ensureAgentTaskManager()
	}

	var paths []string
	deferredByCwd := make(map[string]*deferredAttachmentCleanup)
	getDeferred := func(cwd string) *deferredAttachmentCleanup {
		key := filepath.Clean(strings.TrimSpace(cwd))
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		d, ok := deferredByCwd[key]
		if !ok {
			d = &deferredAttachmentCleanup{cwd: cwd}
			deferredByCwd[key] = d
		}
		return d
	}

	for _, st := range stagedItems {
		if mgr != nil && strings.TrimSpace(st.cwd) != "" && mgr.HasActiveTaskInWorkspace(st.cwd) {
			d := getDeferred(st.cwd)
			d.files = append(d.files, st.att.AbsPath)
			continue
		}
		paths = append(paths, st.att.AbsPath)
	}

	var immediateDirs []string
	for _, dir := range dirs {
		parentCwd := filepath.Dir(dir)
		if mgr != nil && strings.TrimSpace(parentCwd) != "" && mgr.HasActiveTaskInWorkspace(parentCwd) {
			d := getDeferred(parentCwd)
			d.dirs = append(d.dirs, dir)
			continue
		}
		immediateDirs = append(immediateDirs, dir)
	}

	if len(paths) > 0 || len(immediateDirs) > 0 {
		_ = agentcli.WithActiveConsoleUserFS(func() error {
			for _, p := range paths {
				_ = os.Remove(p)
			}
			for _, d := range immediateDirs {
				// Only succeeds when the directory is empty.
				_ = os.Remove(d)
			}
			return nil
		})
	}
	if mgr != nil {
		for _, d := range deferredByCwd {
			mgr.DeferAttachmentCleanup(d.cwd, d.files, d.dirs)
		}
	}
}

func abortActiveUpload(up *activeAgentUpload) {
	if up == nil {
		return
	}
	if up.file != nil {
		_ = up.file.Close()
	}
	if up.absPath != "" {
		_ = agentcli.WithActiveConsoleUserFS(func() error { return os.Remove(up.absPath) })
	}
}

func ensureSafeAttachmentsDir(realCwd, attDir string) error {
	if err := winlock.RejectReparsePointPath(realCwd); err != nil {
		return err
	}
	if fi, err := os.Lstat(attDir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to use symlinked .deskpeer-attachments directory")
		}
		if !fi.IsDir() {
			return errors.New(".deskpeer-attachments exists and is not a directory")
		}
		return winlock.RejectReparsePointPath(attDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Mkdir(attDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return winlock.RejectReparsePointPath(attDir)
}

func shortUploadPrefix(uploadID string) string {
	trimmed := strings.TrimSpace(uploadID)
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 8 {
				break
			}
		}
	}
	if b.Len() == 0 {
		b.WriteString("att")
	}
	sum := sha256.Sum256([]byte(trimmed))
	return b.String() + "_" + hex.EncodeToString(sum[:4])
}

func agentPathsEqual(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if runtime.GOOS == "windows" {
		if strings.EqualFold(ca, cb) {
			return true
		}
	} else if ca == cb {
		return true
	}
	if ra, err := filepath.EvalSymlinks(ca); err == nil {
		ca = filepath.Clean(ra)
	}
	if rb, err := filepath.EvalSymlinks(cb); err == nil {
		cb = filepath.Clean(rb)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
