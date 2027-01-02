package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
)

type agentPendingAttachment struct {
	id          string
	name        string
	mimeType    string
	size        int64
	isImage     bool
	relPath     string
	localPath   string
	hostPath    string
	rawData     []byte
	previewData []byte
	uploading   bool
	progress    float32
	ready       bool
	errText     string
	cancelled   bool
}

func (a *agentPendingAttachment) toBridge() uibridge.AgentAttachmentState {
	if a == nil {
		return uibridge.AgentAttachmentState{}
	}
	return uibridge.AgentAttachmentState{
		ID:          a.id,
		Name:        a.name,
		MimeType:    a.mimeType,
		Size:        a.size,
		IsImage:     a.isImage,
		RelPath:     a.relPath,
		PreviewData: a.previewData,
		Uploading:   a.uploading,
		Progress:    a.progress,
		Ready:       a.ready,
		CanRetry:    a.errText != "" && !a.uploading && (len(a.rawData) > 0 || strings.TrimSpace(a.localPath) != "" || strings.TrimSpace(a.hostPath) != ""),
		ErrorText:   a.errText,
	}
}

func (cs *controllerSession) chooseAgentAttachments() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	picker := as.pickAttachmentsFn
	as.mu.Unlock()
	if cwd == "" {
		cs.setAgentErrText(tr("Select an allowed workspace directory first."))
		return
	}
	if picker == nil {
		var parent *mygo.Window
		if cs.app != nil {
			parent = cs.app.sessionWin.Load()
		}
		picker = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:   parent,
				Title:    tr("Attach images or files"),
				Multiple: true,
			})
		}
	}
	go func() {
		paths, err := picker()
		if err != nil {
			cs.setAgentErrText(readableError(err))
			return
		}
		for _, p := range paths {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			cs.uploadAgentAttachmentFile(trimmed)
		}
	}()
}

func (cs *controllerSession) attachAgentClipboardImageBytes(data []byte) {
	as := cs.ensureAgentState()
	if as == nil || len(data) == 0 {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	as.mu.Unlock()
	if cwd == "" {
		cs.setAgentErrText(tr("Select an allowed workspace directory first."))
		return
	}
	name := fmt.Sprintf("screenshot-%s.png", time.Now().Format("150405"))
	cs.uploadAgentAttachmentBytes(name, "image/png", append([]byte(nil), data...))
}

func (cs *controllerSession) attachAgentLocalFiles(paths []string) {
	as := cs.ensureAgentState()
	if as == nil || len(paths) == 0 {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	as.mu.Unlock()
	if cwd == "" {
		cs.setAgentErrText(tr("Select an allowed workspace directory first."))
		return
	}
	copied := sanitizeDroppedLocalPaths(paths)
	if len(copied) == 0 {
		return
	}
	go func() {
		for _, p := range copied {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			cs.uploadAgentAttachmentFile(trimmed)
		}
	}()
}

func (cs *controllerSession) pasteAgentClipboardImage() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	as.mu.Unlock()
	if cwd == "" {
		cs.setAgentErrText(tr("Select an allowed workspace directory first."))
		return
	}
	go func() {
		kind, data, err := clipboard.New().Read()
		if err != nil || len(data) == 0 {
			cs.showSessionToast(tr("No image in clipboard"), badgeNeutral)
			return
		}
		switch kind {
		case clipboard.KindPNG:
			cs.attachAgentClipboardImageBytes(data)
		case clipboard.KindFiles:
			paths, decErr := clipboard.DecodeFiles(data)
			if decErr != nil || len(paths) == 0 {
				cs.showSessionToast(tr("No image in clipboard"), badgeNeutral)
				return
			}
			for _, p := range paths {
				trimmed := strings.TrimSpace(p)
				if trimmed != "" {
					cs.uploadAgentAttachmentFile(trimmed)
				}
			}
		default:
			cs.showSessionToast(tr("No image in clipboard"), badgeNeutral)
		}
	}()
}

func (cs *controllerSession) uploadAgentAttachmentFile(path string) {
	info, err := os.Stat(path)
	if err != nil {
		cs.setAgentErrText(readableError(err))
		return
	}
	if info.IsDir() {
		cs.setAgentErrText(tr("Folders cannot be attached directly. Select individual images or files."))
		return
	}
	if info.Size() > protocol.AgentMaxAttachmentBytes {
		cs.setAgentErrText(trf("Attachment exceeds the %d MB limit.", protocol.AgentMaxAttachmentBytes/(1024*1024)))
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		cs.setAgentErrText(readableError(err))
		return
	}
	name := filepath.Base(path)
	mimeType := strings.TrimSpace(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))))
	if idx := strings.IndexByte(mimeType, ';'); idx >= 0 {
		mimeType = strings.TrimSpace(mimeType[:idx])
	}
	cs.uploadAgentAttachmentBytesWithSource(name, mimeType, path, data)
}

func (cs *controllerSession) uploadAgentAttachmentBytes(name, mimeType string, data []byte) {
	cs.uploadAgentAttachmentBytesWithSource(name, mimeType, "", data)
}

func (cs *controllerSession) uploadAgentAttachmentBytesWithSource(name, mimeType, localPath string, data []byte) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	if int64(len(data)) > protocol.AgentMaxAttachmentBytes {
		cs.setAgentErrText(trf("Attachment exceeds the %d MB limit.", protocol.AgentMaxAttachmentBytes/(1024*1024)))
		return
	}
	safeName := agentcli.SanitizeAttachmentName(name)
	isImg := agentcli.IsImageAttachment(safeName, mimeType)

	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.mu.Unlock()
		cs.setAgentErrText(tr("Select an allowed workspace directory first."))
		return
	}
	if len(as.pendingAttachments) >= protocol.AgentMaxAttachmentsPerRun {
		as.mu.Unlock()
		cs.setAgentErrText(trf("You can attach up to %d files per message.", protocol.AgentMaxAttachmentsPerRun))
		return
	}
	uploadID := protocol.NewID()
	rawCopy := append([]byte(nil), data...)
	var previewCopy []byte
	if isImg && len(rawCopy) > 0 {
		previewCopy = rawCopy
	}
	item := &agentPendingAttachment{
		id:          uploadID,
		name:        safeName,
		mimeType:    strings.TrimSpace(mimeType),
		size:        int64(len(rawCopy)),
		isImage:     isImg,
		localPath:   strings.TrimSpace(localPath),
		rawData:     rawCopy,
		previewData: previewCopy,
		uploading:   true,
		progress:    0,
	}
	as.pendingAttachments = append(as.pendingAttachments, item)
	if isImg && len(previewCopy) > 0 {
		ck := as.ensureCockpitLocked()
		ck.artifactsByID[uploadID] = &agentArtifactDownload{
			state: uibridge.AgentArtifactState{
				ID:       uploadID,
				Name:     safeName,
				MimeType: strings.TrimSpace(mimeType),
				Size:     int64(len(previewCopy)),
				IsImage:  true,
				Data:     previewCopy,
			},
		}
	}
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	go cs.streamAgentAttachmentUpload(item, cwd, data)
}

func (cs *controllerSession) streamAgentAttachmentUpload(item *agentPendingAttachment, cwd string, data []byte) {
	fail := func(errMsg string) {
		as := cs.ensureAgentState()
		if as == nil {
			return
		}
		as.mu.Lock()
		if !item.cancelled {
			item.uploading = false
			item.ready = false
			item.errText = errMsg
			as.errText = errMsg
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadStart,
		RequestID: protocol.NewID(),
		UploadID:  item.id,
		Cwd:       cwd,
		FileName:  item.name,
		MimeType:  item.mimeType,
		Size:      int64(len(data)),
	}); err != nil {
		fail(err.Error())
		return
	}

	hasher := sha256.New()
	total := len(data)
	for offset := 0; offset < total; offset += protocol.AgentMaxUploadChunk {
		if cs.closed.Load() || cs.isPendingAttachmentCancelled(item) {
			return
		}
		cs.waitAgentUploadBackpressure()
		end := min(total, offset+protocol.AgentMaxUploadChunk)
		chunk := data[offset:end]
		_, _ = hasher.Write(chunk)
		if err := cs.sendAgentMsg(protocol.AgentMessage{
			Type:     protocol.AgentMsgUploadChunk,
			UploadID: item.id,
			Offset:   int64(offset),
			Data:     protocol.EncodeAgentUploadData(chunk),
		}); err != nil {
			fail(err.Error())
			return
		}
		as := cs.ensureAgentState()
		if as != nil && total > 0 {
			as.mu.Lock()
			if !item.cancelled && item.uploading {
				item.progress = float32(end) / float32(total)
			}
			as.mu.Unlock()
			cs.scheduleAgentUIRefresh()
		}
	}

	if cs.closed.Load() || cs.isPendingAttachmentCancelled(item) {
		return
	}
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgUploadFinish,
		RequestID: protocol.NewID(),
		UploadID:  item.id,
		Sha256:    hex.EncodeToString(hasher.Sum(nil)),
	}); err != nil {
		fail(err.Error())
	}
}

func (cs *controllerSession) isPendingAttachmentCancelled(item *agentPendingAttachment) bool {
	as := cs.ensureAgentState()
	if as == nil || item == nil {
		return true
	}
	as.mu.Lock()
	defer as.mu.Unlock()
	return item.cancelled
}

func (cs *controllerSession) waitAgentUploadBackpressure() {
	if cs == nil || cs.channels.Agent == nil {
		return
	}
	dc := cs.channels.Agent
	deadline := time.Now().Add(3 * time.Second)
	for !cs.closed.Load() && dc.ReadyState() == webrtc.DataChannelStateOpen && dc.BufferedAmount() > 256*1024 {
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (cs *controllerSession) handleAgentUploadAck(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	if as == nil || msg.Attachment == nil {
		return
	}
	uploadID := strings.TrimSpace(msg.UploadID)
	if uploadID == "" {
		uploadID = strings.TrimSpace(msg.Attachment.ID)
	}
	as.mu.Lock()
	for _, att := range as.pendingAttachments {
		if att.id == uploadID {
			att.uploading = false
			att.progress = 1
			att.ready = true
			att.errText = ""
			att.rawData = nil
			if msg.Attachment.RelPath != "" {
				att.relPath = msg.Attachment.RelPath
			}
			if msg.Attachment.Name != "" {
				att.name = msg.Attachment.Name
			}
			att.isImage = msg.Attachment.IsImage
			break
		}
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) removeAgentAttachment(id string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	targetID := strings.TrimSpace(id)
	var found bool
	as.mu.Lock()
	next := as.pendingAttachments[:0]
	for _, att := range as.pendingAttachments {
		if att.id == targetID {
			att.cancelled = true
			att.rawData = nil
			found = true
			continue
		}
		next = append(next, att)
	}
	as.pendingAttachments = next
	as.mu.Unlock()
	if found {
		_ = cs.sendAgentMsg(protocol.AgentMessage{
			Type:     protocol.AgentMsgUploadCancel,
			UploadID: targetID,
		})
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) retryAgentAttachment(id string) {
	as := cs.ensureAgentState()
	targetID := strings.TrimSpace(id)
	if as == nil || targetID == "" {
		return
	}
	newUploadID := protocol.NewID()
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.errText = tr("Select an allowed workspace directory first.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	var target *agentPendingAttachment
	for _, att := range as.pendingAttachments {
		if att.id == targetID {
			target = att
			break
		}
	}
	if target == nil || target.uploading || strings.TrimSpace(target.errText) == "" {
		as.mu.Unlock()
		return
	}
	hostPath := strings.TrimSpace(target.hostPath)
	localPath := strings.TrimSpace(target.localPath)
	rawCopy := append([]byte(nil), target.rawData...)
	if hostPath == "" && localPath == "" && len(rawCopy) == 0 {
		as.mu.Unlock()
		return
	}
	target.id = newUploadID
	target.cancelled = false
	target.uploading = true
	target.ready = false
	target.errText = ""
	target.progress = 0
	if hostPath != "" {
		target.progress = 0.5
	}
	if target.isImage && len(target.previewData) > 0 {
		ck := as.ensureCockpitLocked()
		ck.artifactsByID[newUploadID] = &agentArtifactDownload{
			state: uibridge.AgentArtifactState{
				ID:       newUploadID,
				Name:     target.name,
				MimeType: target.mimeType,
				Size:     int64(len(target.previewData)),
				IsImage:  true,
				Data:     target.previewData,
			},
		}
	}
	var hostReqID string
	if hostPath != "" {
		hostReqID = protocol.NewID()
		as.ensureCockpitLocked().hostAttachReqID = hostReqID
	}
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if hostPath != "" {
		if err := cs.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgAttachHostFile,
			RequestID: hostReqID,
			UploadID:  newUploadID,
			Cwd:       cwd,
			Path:      hostPath,
		}); err != nil {
			as.mu.Lock()
			if target.id == newUploadID && !target.cancelled {
				target.uploading = false
				target.ready = false
				target.errText = err.Error()
				as.errText = err.Error()
			}
			as.mu.Unlock()
			cs.updateSessionUI(func() {})
		}
		return
	}

	go func() {
		data := rawCopy
		if len(data) == 0 && localPath != "" {
			readBytes, err := os.ReadFile(localPath)
			if err != nil {
				errMsg := readableError(err)
				as.mu.Lock()
				if target.id == newUploadID && !target.cancelled {
					target.uploading = false
					target.ready = false
					target.errText = errMsg
					as.errText = errMsg
				}
				as.mu.Unlock()
				cs.updateSessionUI(func() {})
				return
			}
			data = readBytes
			as.mu.Lock()
			if target.id == newUploadID && !target.cancelled {
				target.rawData = append([]byte(nil), data...)
				target.size = int64(len(data))
			}
			as.mu.Unlock()
		}
		cs.streamAgentAttachmentUpload(target, cwd, data)
	}()
}

func (cs *controllerSession) clearAgentPendingAttachmentsLocked() []string {
	as := cs.ensureAgentState()
	if as == nil || len(as.pendingAttachments) == 0 {
		return nil
	}
	cancelIDs := make([]string, 0, len(as.pendingAttachments))
	for _, att := range as.pendingAttachments {
		att.cancelled = true
		cancelIDs = append(cancelIDs, att.id)
	}
	as.pendingAttachments = nil
	return cancelIDs
}

func (cs *controllerSession) sendCancelUploads(ids []string) {
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			_ = cs.sendAgentMsg(protocol.AgentMessage{
				Type:     protocol.AgentMsgUploadCancel,
				UploadID: id,
			})
		}
	}
}

func (cs *controllerSession) dismissAgentError() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.errText = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentErrText(msg string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	as.errText = strings.TrimSpace(msg)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func localizeAgentUploadErrorCode(code, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "attachment_too_large":
		return trf("Attachment exceeds the %d MB limit.", protocol.AgentMaxAttachmentBytes/(1024*1024))
	case "attachment_limit":
		return tr("Attachment quota reached for this session.")
	case "attachment_not_found":
		return tr("One or more attachments are no longer available on the host. Re-attach and try again.")
	case "upload_failed":
		return tr("Failed to upload attachment to the host workspace.")
	case "upload_not_found":
		return tr("Attachment upload session expired. Re-attach and try again.")
	case "upload_exists":
		return tr("Duplicate attachment upload ID was rejected by the host.")
	default:
		return strings.TrimSpace(fallback)
	}
}

func (cs *controllerSession) retryAgentMessage(assistantMsgID string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	if as.activeRunID != "" {
		as.mu.Unlock()
		return
	}
	var userMsg *agentChatMessage
	for i := len(as.messages) - 1; i >= 0; i-- {
		if as.messages[i].id != assistantMsgID {
			continue
		}
		target := as.messages[i]
		if target.role == "user" {
			userMsg = target
			break
		}
		if strings.TrimSpace(target.runID) != "" {
			for j := i - 1; j >= 0; j-- {
				if as.messages[j].role == "user" && as.messages[j].runID == target.runID {
					userMsg = as.messages[j]
					break
				}
			}
		}
		if userMsg == nil {
			for j := i - 1; j >= 0; j-- {
				if as.messages[j].role == "user" {
					userMsg = as.messages[j]
					break
				}
			}
		}
		break
	}
	if userMsg == nil {
		as.mu.Unlock()
		return
	}
	prompt := strings.TrimSpace(userMsg.text)
	attachments := append([]uibridge.AgentAttachmentState(nil), userMsg.attachments...)
	as.mu.Unlock()
	if prompt == "" && len(attachments) == 0 {
		return
	}
	_ = cs.sendAgentPromptWith(prompt, attachments, false)
}
