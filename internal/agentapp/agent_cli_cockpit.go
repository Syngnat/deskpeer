package agentapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

func (s *liveSession) resolveAgentWorkspaceOnly(rawCwd string) (agentcli.Policy, string, error) {
	if s == nil || s.agent == nil {
		return agentcli.Policy{}, "", errors.New("agent session is unavailable")
	}
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		return agentcli.Policy{}, "", err
	}
	if !policy.Enabled {
		s.stopActiveAgentWorkload()
		return agentcli.Policy{}, "", errAgentCLIDisabled
	}
	if s.isExternalController() && !policy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		return agentcli.Policy{}, "", errAgentCLIGuestDisabled
	}
	cwd := strings.TrimSpace(rawCwd)
	if cwd == "" && len(policy.AllowedRoots) > 0 {
		cwd = policy.AllowedRoots[0]
	}
	realCwd, err := agentcli.ValidateWorkspaceDir(cwd, policy.AllowedRoots)
	if err != nil {
		return agentcli.Policy{}, "", err
	}
	return policy, realCwd, nil
}

func (s *liveSession) handleAgentGitDiff(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	diff, err := agentcli.GitDiffInRoots(ctx, realCwd, msg.Path, policy.AllowedRoots)
	if err != nil {
		code := agentCLIErrorCode(err)
		if errors.Is(err, agentcli.ErrNotGitRepo) {
			code = "not_git_repo"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitDiffResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		GitDiff:   &diff,
	})
}

func (s *liveSession) handleAgentGitRevertFile(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Git write operations are restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	if s.agent != nil && s.agent.ensureAgentTaskManager().HasActiveTaskInWorkspaceOrConv(realCwd, msg.ConversationID) {
		s.sendAgentError(msg.RequestID, "", "", "run_already_active", "Cannot revert files while an AI Agent task is actively running in this workspace.")
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	if err := agentcli.GitRevertFileInRoots(ctx, realCwd, msg.Path, policy.AllowedRoots); err != nil {
		code := agentCLIErrorCode(err)
		if errors.Is(err, agentcli.ErrNotGitRepo) {
			code = "not_git_repo"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitRevertResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		Path:      msg.Path,
		OK:        true,
		Message:   "Reverted file changes.",
	})
}

func (s *liveSession) handleAgentReadFile(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	preview, err := agentcli.ReadWorkspaceFilePreview(realCwd, msg.Path, msg.StartLine, msg.MaxLines)
	if err != nil {
		code := agentCLIErrorCode(err)
		switch {
		case errors.Is(err, agentcli.ErrFileNotFound):
			code = "file_not_found"
		case errors.Is(err, agentcli.ErrFileTooLarge):
			code = "file_too_large"
		case errors.Is(err, agentcli.ErrBinaryFile):
			code = "binary_file"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:        protocol.AgentMsgFilePreview,
		RequestID:   msg.RequestID,
		Cwd:         realCwd,
		FilePreview: &preview,
	})
}

func (s *liveSession) handleAgentSearchFiles(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	files, err := agentcli.SearchWorkspaceFiles(realCwd, msg.Query, msg.Limit)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgSearchFilesResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		Query:     msg.Query,
		Files:     files,
	})
}

func (s *liveSession) handleAgentHostSnapshot(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() || envFlag("DESKPEER_DISABLE_SNAPSHOT") {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Host display snapshots are only available to the trusted account owner.")
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 8*time.Second)
	defer cancel()
	backend := capture.New()
	if s.agent != nil && s.agent.snapshotCaptureFn != nil {
		backend = s.agent.snapshotCaptureFn()
	} else {
		_ = capture.EnsureMonitors(ctx, backend, 1500*time.Millisecond)
	}
	frame, err := backend.Capture(ctx, msg.MonitorID)
	if err != nil || frame.Image == nil {
		errText := "No active host display available for snapshot."
		if err != nil {
			errText = err.Error()
		}
		s.sendAgentError(msg.RequestID, "", "", "snapshot_unavailable", errText)
		return
	}
	maxWidth := msg.MaxWidth
	if maxWidth <= 0 || maxWidth > 1920 {
		maxWidth = 1280
	}
	img := downscaleImageWidth(frame.Image, maxWidth)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		s.sendAgentError(msg.RequestID, "", "", "snapshot_unavailable", err.Error())
		return
	}
	raw := buf.Bytes()
	if int64(len(raw)) > protocol.AgentMaxArtifactBytes {
		s.sendAgentError(msg.RequestID, "", "", "file_too_large", "Snapshot exceeds artifact size limit.")
		return
	}
	sum := sha256.Sum256(raw)
	shaHex := hex.EncodeToString(sum[:])
	attID := "snap-" + protocol.NewID()[:12]
	artID := "art-" + protocol.NewID()[:12]
	fileName := fmt.Sprintf("host-snapshot-%d.jpg", time.Now().UTC().Unix())
	staged, err := s.stageGeneratedAttachment(realCwd, attID, fileName, "image/jpeg", raw)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", "snapshot_unavailable", err.Error())
		return
	}
	bounds := img.Bounds()
	if s.agent != nil {
		s.agent.ensureAgentTaskManager().RegisterArtifact(artID, realCwd, staged.RelPath, s.id, !s.isOwnerSession())
	}
	artifact := protocol.AgentArtifact{
		ID:           artID,
		Name:         fileName,
		MimeType:     "image/jpeg",
		Size:         int64(len(raw)),
		Sha256:       shaHex,
		IsImage:      true,
		RelPath:      staged.RelPath,
		Kind:         "snapshot",
		Width:        bounds.Dx(),
		Height:       bounds.Dy(),
		AttachmentID: staged.ID,
	}
	attProto := &protocol.AgentAttachment{
		ID:       staged.ID,
		Name:     staged.Name,
		MimeType: staged.MimeType,
		Size:     staged.Size,
		IsImage:  staged.IsImage,
		RelPath:  staged.RelPath,
	}
	s.sendAgentArtifactBytes(msg.RequestID, artifact, attProto, raw)
}

func (s *liveSession) handleAgentDownloadArtifact(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	relOrPath := strings.TrimSpace(msg.Path)
	if relOrPath == "" && strings.TrimSpace(msg.ArtifactID) != "" {
		if s.agent != nil {
			if p, ok := s.agent.ensureAgentTaskManager().LookupArtifact(msg.ArtifactID, realCwd, s.id, !s.isOwnerSession()); ok {
				relOrPath = p
			}
		}
		if relOrPath == "" {
			if st, ok := s.lookupStagedAttachment(msg.ArtifactID, realCwd); ok {
				relOrPath = st.RelPath
			}
		}
	}
	if relOrPath == "" {
		s.sendAgentError(msg.RequestID, "", "", "artifact_not_found", "Artifact path or id not found.")
		return
	}
	absPath, relSlash, err := agentcli.ResolveWorkspaceFile(realCwd, relOrPath)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", "artifact_not_found", err.Error())
		return
	}
	var raw []byte
	var fileSize int64
	err = agentcli.WithActiveConsoleUserFS(func() error {
		if rErr := winlock.RejectReparsePointPath(absPath); rErr != nil {
			return agentcli.ErrWorkspaceNotAllowed
		}
		info, sErr := os.Lstat(absPath)
		if sErr != nil {
			return sErr
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return agentcli.ErrInvalidRelPath
		}
		if info.Size() > protocol.AgentMaxArtifactBytes {
			return agentcli.ErrFileTooLarge
		}
		f, oErr := os.Open(absPath)
		if oErr != nil {
			return oErr
		}
		defer f.Close()
		fInfo, fErr := f.Stat()
		if fErr != nil || !fInfo.Mode().IsRegular() || !os.SameFile(info, fInfo) {
			return agentcli.ErrWorkspaceNotAllowed
		}
		fileSize = fInfo.Size()
		if fileSize > protocol.AgentMaxArtifactBytes {
			return agentcli.ErrFileTooLarge
		}
		data, rErr := io.ReadAll(io.LimitReader(f, protocol.AgentMaxArtifactBytes+1))
		if rErr != nil {
			return rErr
		}
		if int64(len(data)) > protocol.AgentMaxArtifactBytes {
			return agentcli.ErrFileTooLarge
		}
		fileSize = int64(len(data))
		raw = data
		return nil
	})
	if err != nil {
		code := "artifact_not_found"
		if errors.Is(err, agentcli.ErrFileTooLarge) {
			code = "file_too_large"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	sum := sha256.Sum256(raw)
	name := filepath.Base(relSlash)
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	artID := strings.TrimSpace(msg.ArtifactID)
	if artID == "" {
		artID = "art-" + protocol.NewID()[:12]
	}
	artifact := protocol.AgentArtifact{
		ID:       artID,
		Name:     name,
		MimeType: mimeType,
		Size:     fileSize,
		Sha256:   hex.EncodeToString(sum[:]),
		IsImage:  agentcli.IsImageAttachment(name, mimeType),
		RelPath:  relSlash,
		Kind:     "file",
	}
	s.sendAgentArtifactBytes(msg.RequestID, artifact, nil, raw)
}

func (s *liveSession) sendAgentArtifactBytes(reqID string, artifact protocol.AgentArtifact, att *protocol.AgentAttachment, raw []byte) {
	ctx := s.sessionContext()
	if !s.sendAgentMsgCtx(ctx, protocol.AgentMessage{
		Type:       protocol.AgentMsgArtifactMeta,
		RequestID:  reqID,
		ArtifactID: artifact.ID,
		Artifact:   &artifact,
		Attachment: att,
	}) {
		return
	}
	for offset := 0; offset < len(raw); offset += protocol.AgentMaxArtifactChunk {
		if s.isAgentClosed() {
			return
		}
		end := offset + protocol.AgentMaxArtifactChunk
		if end > len(raw) {
			end = len(raw)
		}
		if !s.sendAgentMsgCtx(ctx, protocol.AgentMessage{
			Type:       protocol.AgentMsgArtifactChunk,
			RequestID:  reqID,
			ArtifactID: artifact.ID,
			Offset:     int64(offset),
			Data:       protocol.EncodeAgentArtifactData(raw[offset:end]),
		}) {
			return
		}
	}
	s.sendAgentMsgCtx(ctx, protocol.AgentMessage{
		Type:       protocol.AgentMsgArtifactDone,
		RequestID:  reqID,
		ArtifactID: artifact.ID,
		Sha256:     artifact.Sha256,
		Size:       int64(len(raw)),
	})
}

func (s *liveSession) handleAgentApprovalDecision(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	req, task, err := mgr.ResolveApprovalOption(msg.ApprovalID, msg.Decision, msg.OptionID, s.id, !s.isOwnerSession())
	if err != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, "", "approval_not_found", err.Error())
		return
	}
	if task != nil {
		task.UpdateStatus(mgr, protocol.AgentTaskStatusRunning, "", nil)
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventApprovalResolved,
			Approval: &req,
		})
	}
}

func (s *liveSession) handleAgentQuestionAnswer(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	req, task, err := mgr.ResolveQuestion(msg.QuestionID, msg.Answers, msg.Cancelled, s.id, !s.isOwnerSession())
	if err != nil {
		s.sendAgentError(msg.RequestID, msg.RunID, "", "question_not_found", err.Error())
		return
	}
	if task != nil {
		task.UpdateStatus(mgr, protocol.AgentTaskStatusRunning, "", nil)
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventQuestionResolved,
			Question: &req,
		})
	}
}

func (s *liveSession) handleAgentRollbackCheckpoint(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	mgr := s.agent.ensureAgentTaskManager()
	nonOwner := !s.isOwnerSession()
	cp, ok := mgr.checkpoints.Get(msg.CheckpointID)
	if !ok || !agentPathsEqual(cp.Cwd, realCwd) || (nonOwner && (!cp.ExternalGuest || cp.OwnerSessionID != s.id)) {
		s.sendAgentError(msg.RequestID, "", "", "checkpoint_not_found", "Git checkpoint not found for this workspace.")
		return
	}
	if mgr.HasActiveTaskInWorkspaceOrConv(realCwd, msg.ConversationID) {
		s.sendAgentError(msg.RequestID, "", "", "run_already_active", "Cannot roll back checkpoint while an AI Agent task is actively running in this workspace.")
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	res, err := agentcli.RollbackGitCheckpoint(ctx, cp)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", "checkpoint_not_found", err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:          protocol.AgentMsgRollbackResult,
		RequestID:     msg.RequestID,
		Cwd:           realCwd,
		CheckpointID:  cp.ID,
		OK:            true,
		RestoredFiles: res.RestoredFiles,
		RemovedFiles:  res.RemovedFiles,
		Message:       "Workspace rolled back to pre-turn checkpoint.",
	})
}

func downscaleImageWidth(src image.Image, maxWidth int) image.Image {
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= maxWidth || w <= 0 || h <= 0 {
		return src
	}
	newW := maxWidth
	newH := (h * newW) / w
	if newH < 1 {
		newH = 1
	}
	xOffsets := make([]int, newW)
	for x := 0; x < newW; x++ {
		xOffsets[x] = ((x * w) / newW) * 4
	}
	switch s := src.(type) {
	case *image.RGBA:
		dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
		for y := 0; y < newH; y++ {
			sy := (y * h) / newH
			srcRow := sy * s.Stride
			dstRow := y * dst.Stride
			for x := 0; x < newW; x++ {
				si := srcRow + xOffsets[x]
				di := dstRow + x*4
				copy(dst.Pix[di:di+4], s.Pix[si:si+4])
			}
		}
		return dst
	case *image.NRGBA:
		dst := image.NewNRGBA(image.Rect(0, 0, newW, newH))
		for y := 0; y < newH; y++ {
			sy := (y * h) / newH
			srcRow := sy * s.Stride
			dstRow := y * dst.Stride
			for x := 0; x < newW; x++ {
				si := srcRow + xOffsets[x]
				di := dstRow + x*4
				copy(dst.Pix[di:di+4], s.Pix[si:si+4])
			}
		}
		return dst
	default:
		dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
		for y := 0; y < newH; y++ {
			sy := b.Min.Y + (y*h)/newH
			for x := 0; x < newW; x++ {
				sx := b.Min.X + (x*w)/newW
				dst.Set(x, y, src.At(sx, sy))
			}
		}
		return dst
	}
}

func validateEscalationDir(raw string) (string, error) {
	trimmed := stripAgentWindowsVerbatimPrefix(strings.TrimSpace(raw))
	if trimmed == "" || !filepath.IsAbs(trimmed) || strings.ContainsRune(trimmed, 0) {
		return "", agentcli.ErrWorkspaceInvalid
	}
	cleaned := filepath.Clean(trimmed)
	var out string
	err := agentcli.WithActiveConsoleUserFS(func() error {
		if rErr := winlock.RejectReparsePointPath(cleaned); rErr != nil {
			return rErr
		}
		resolved, eErr := filepath.EvalSymlinks(cleaned)
		if eErr != nil {
			return eErr
		}
		resolved = stripAgentWindowsVerbatimPrefix(filepath.Clean(resolved))
		info, sErr := os.Stat(resolved)
		if sErr != nil {
			return sErr
		}
		if !info.IsDir() {
			return agentcli.ErrWorkspaceInvalid
		}
		out = resolved
		return nil
	})
	return out, err
}

var outputArtifactExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true,
	".svg": true, ".pdf": true, ".csv": true, ".html": true, ".md": true, ".json": true,
}

func collectTurnOutputArtifacts(
	mgr *agentTaskManager,
	realCwd string,
	cp *agentcli.GitCheckpoint,
	diff protocol.AgentGitDiff,
	ownerSessionID string,
	externalGuest bool,
) []protocol.AgentArtifact {
	var out []protocol.AgentArtifact
	for _, f := range diff.Files {
		if len(out) >= 6 {
			break
		}
		if f.Status != "A" && f.Status != "?" {
			continue
		}
		if strings.HasPrefix(f.Path, agentcli.AttachmentsDirName+"/") || f.Path == agentcli.AttachmentsDirName {
			continue
		}
		if cp != nil {
			if _, pre := cp.PreTurnUntracked[f.Path]; pre {
				continue
			}
		}
		ext := strings.ToLower(filepath.Ext(f.Path))
		if !outputArtifactExts[ext] {
			continue
		}
		absPath, relSlash, err := agentcli.ResolveWorkspaceFile(realCwd, f.Path)
		if err != nil {
			continue
		}
		var size int64
		if sErr := agentcli.WithActiveConsoleUserFS(func() error {
			info, stErr := os.Stat(absPath)
			if stErr != nil || info.IsDir() || info.Size() > protocol.AgentMaxArtifactBytes {
				return errors.New("skip")
			}
			size = info.Size()
			return nil
		}); sErr != nil {
			continue
		}
		name := filepath.Base(relSlash)
		mt := mime.TypeByExtension(ext)
		if mt == "" {
			mt = "application/octet-stream"
		}
		artID := "art-" + protocol.NewID()[:12]
		if mgr != nil {
			mgr.RegisterArtifact(artID, realCwd, relSlash, ownerSessionID, externalGuest)
		}
		out = append(out, protocol.AgentArtifact{
			ID:       artID,
			Name:     name,
			MimeType: mt,
			Size:     size,
			IsImage:  agentcli.IsImageAttachment(name, mt),
			RelPath:  relSlash,
			Kind:     "output",
		})
	}
	return out
}
