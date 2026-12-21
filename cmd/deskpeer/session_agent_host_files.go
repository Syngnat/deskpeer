package main

import (
	"path"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func (cs *controllerSession) openAgentHostFilePicker() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	if cwd == "" {
		as.errText = tr("Select an allowed workspace directory first.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	ck := as.ensureCockpitLocked()
	ck.hostPickerOpen = true
	ck.hostPickerQuery = ""
	ck.hostPickerErr = ""
	startPath := strings.TrimSpace(ck.hostPickerPath)
	if startPath == "" || ck.hostPickerLastCwd != cwd {
		startPath = cwd
		ck.hostPickerLastCwd = cwd
	}
	as.mu.Unlock()
	cs.browseAgentHostFiles(startPath, false)
}

func (cs *controllerSession) closeAgentHostFilePicker() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.hostPickerOpen = false
	ck.hostPickerQuery = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setAgentHostFileQuery(query string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	ck.hostPickerQuery = query
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) browseAgentHostFiles(targetPath string, allDisks bool) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	reqID := protocol.NewID()
	trimmedPath := strings.TrimSpace(targetPath)
	query := ""
	if allDisks {
		trimmedPath = ""
		query = "all_disks"
	}

	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	ck := as.ensureCockpitLocked()
	if cwd == "" {
		ck.hostPickerLoading = false
		ck.hostPickerErr = tr("Select an allowed workspace directory first.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	ck.hostPickerLoading = true
	ck.hostPickerErr = ""
	ck.hostPickerReqID = reqID
	ck.hostPickerQuery = ""
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHostBrowse,
		RequestID: reqID,
		Cwd:       cwd,
		Path:      trimmedPath,
		Query:     query,
	}); err != nil {
		as.mu.Lock()
		ck := as.ensureCockpitLocked()
		if ck.hostPickerReqID == reqID {
			ck.hostPickerLoading = false
			ck.hostPickerErr = err.Error()
		}
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) handleHostBrowseResult(msg protocol.AgentMessage) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	as.mu.Lock()
	ck := as.ensureCockpitLocked()
	if msg.RequestID != "" && ck.hostPickerReqID != "" && msg.RequestID != ck.hostPickerReqID {
		as.mu.Unlock()
		return
	}
	ck.hostPickerLoading = false
	ck.hostPickerErr = ""
	ck.hostPickerPath = strings.TrimSpace(msg.Path)
	ck.hostPickerParent = strings.TrimSpace(msg.ParentPath)
	ck.hostPickerTruncated = msg.Truncated
	ck.hostPickerRoots = append([]protocol.AgentHostRoot(nil), msg.HostRoots...)
	ck.hostPickerEntries = append([]protocol.AgentHostEntry(nil), msg.HostEntries...)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) attachAgentHostFile(hostPath string) {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	target := strings.TrimSpace(hostPath)
	if target == "" {
		return
	}

	reqID := protocol.NewID()
	uploadID := protocol.NewID()

	as.mu.Lock()
	cwd := strings.TrimSpace(as.currentCwd)
	ck := as.ensureCockpitLocked()
	if cwd == "" {
		ck.hostPickerErr = tr("Select an allowed workspace directory first.")
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	for _, att := range as.pendingAttachments {
		if !att.cancelled && att.hostPath == target && (att.ready || att.uploading) {
			as.mu.Unlock()
			return
		}
	}
	if len(as.pendingAttachments) >= protocol.AgentMaxAttachmentsPerRun {
		ck.hostPickerErr = trf("You can attach up to %d files per message.", protocol.AgentMaxAttachmentsPerRun)
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}

	name := remoteBaseName(target)
	var size int64
	var isImage bool
	for _, entry := range ck.hostPickerEntries {
		if entry.Path == target {
			if entry.IsDir {
				as.mu.Unlock()
				return
			}
			if strings.TrimSpace(entry.Name) != "" {
				name = entry.Name
			}
			size = entry.Size
			isImage = entry.IsImage
			break
		}
	}
	if size > protocol.AgentMaxAttachmentBytes {
		ck.hostPickerErr = trf("Attachment exceeds the %d MB limit.", protocol.AgentMaxAttachmentBytes/(1024*1024))
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}

	item := &agentPendingAttachment{
		id:        uploadID,
		name:      name,
		size:      size,
		isImage:   isImage,
		hostPath:  target,
		uploading: true,
		progress:  0.5,
	}
	as.pendingAttachments = append(as.pendingAttachments, item)
	ck.hostPickerErr = ""
	ck.hostAttachReqID = reqID
	as.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: reqID,
		UploadID:  uploadID,
		Cwd:       cwd,
		Path:      target,
	}); err != nil {
		as.mu.Lock()
		for i, att := range as.pendingAttachments {
			if att.id == uploadID {
				att.cancelled = true
				as.pendingAttachments = append(as.pendingAttachments[:i], as.pendingAttachments[i+1:]...)
				break
			}
		}
		ck := as.ensureCockpitLocked()
		ck.hostPickerErr = err.Error()
		as.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) hostFilePickerSnapshotLocked(as *sessionAgentState) uibridge.AgentHostFilePickerState {
	ck := as.ensureCockpitLocked()
	attached := make(map[string]bool)
	attaching := make(map[string]bool)
	attachedCount := 0
	for _, att := range as.pendingAttachments {
		if att.cancelled {
			continue
		}
		if att.ready && att.errText == "" {
			attachedCount++
		}
		if att.hostPath == "" {
			continue
		}
		if att.ready && att.errText == "" {
			attached[att.hostPath] = true
		} else if att.uploading {
			attaching[att.hostPath] = true
		}
	}

	out := uibridge.AgentHostFilePickerState{
		Open:          ck.hostPickerOpen,
		Loading:       ck.hostPickerLoading,
		ErrorText:     ck.hostPickerErr,
		CurrentPath:   ck.hostPickerPath,
		ParentPath:    ck.hostPickerParent,
		Query:         ck.hostPickerQuery,
		Truncated:     ck.hostPickerTruncated,
		AttachedCount: attachedCount,
	}
	if len(ck.hostPickerRoots) > 0 {
		out.Roots = make([]uibridge.AgentHostRootState, 0, len(ck.hostPickerRoots))
		for _, r := range ck.hostPickerRoots {
			out.Roots = append(out.Roots, uibridge.AgentHostRootState{
				ID:    r.ID,
				Label: r.Label,
				Path:  r.Path,
				Kind:  r.Kind,
			})
		}
	}
	if len(ck.hostPickerEntries) > 0 {
		out.Entries = make([]uibridge.AgentHostEntryState, 0, len(ck.hostPickerEntries))
		for _, e := range ck.hostPickerEntries {
			out.Entries = append(out.Entries, uibridge.AgentHostEntryState{
				Name:      e.Name,
				Path:      e.Path,
				IsDir:     e.IsDir,
				Size:      e.Size,
				ModTime:   e.ModTime,
				IsImage:   e.IsImage,
				Hidden:    e.Hidden,
				Attached:  attached[e.Path],
				Attaching: attaching[e.Path],
			})
		}
	}
	return out
}

func remoteBaseName(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "file"
	}
	normalized := strings.ReplaceAll(trimmed, `\`, "/")
	base := path.Base(normalized)
	if base == "" || base == "." || base == "/" {
		return filepath.Base(trimmed)
	}
	return base
}

func localizeHostFilePickerError(code, fallback string) string {
	normCode := strings.ToLower(strings.TrimSpace(code))
	lowerMsg := strings.ToLower(strings.TrimSpace(fallback))
	if normCode == "invalid_message" && strings.Contains(lowerMsg, "unknown agent message type") {
		return tr("The remote host needs a newer version of DeskPeer to browse and attach remote files directly.")
	}
	if mapped := localizeAgentUploadErrorCode(code, ""); mapped != "" {
		return mapped
	}
	if mapped := localizeCockpitError(code, ""); mapped != "" {
		return mapped
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	return tr("Unable to access remote files right now.")
}
