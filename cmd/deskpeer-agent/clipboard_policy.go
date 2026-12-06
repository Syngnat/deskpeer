package main

import (
	"runtime"
	"time"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const maxIgnoredClipboardFileIDs = 256

func sanitizeClipboardFilesPermissionForOS(perms protocol.Permissions, goos string) protocol.Permissions {
	if !clipboard.SupportsFilesForOS(goos) {
		perms.ClipboardFiles = false
	}
	return perms
}

func sanitizeClipboardFilesPermission(perms protocol.Permissions) protocol.Permissions {
	return sanitizeClipboardFilesPermissionForOS(perms, runtime.GOOS)
}

func isClipboardFileManifest(data []byte) (string, bool) {
	if len(data) == 0 || data[0] != 1 {
		return "", false
	}
	kind, manifest, _, _, _, _, _, err := filetransfer.Decode(data)
	if err != nil || kind != "manifest" || manifest.Purpose != filetransfer.PurposeClipboard {
		return "", false
	}
	return manifest.ID, true
}

func (s *liveSession) recordIgnoredClipboardFileID(id string) {
	if id == "" {
		return
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if s.ignoredClipFileIDs == nil {
		s.ignoredClipFileIDs = make(map[string]struct{})
	}
	if _, exists := s.ignoredClipFileIDs[id]; exists {
		return
	}
	for len(s.ignoredClipFileIDs) >= maxIgnoredClipboardFileIDs && len(s.ignoredClipFileOrder) > 0 {
		oldest := s.ignoredClipFileOrder[0]
		s.ignoredClipFileOrder = s.ignoredClipFileOrder[1:]
		delete(s.ignoredClipFileIDs, oldest)
	}
	if len(s.ignoredClipFileOrder) > maxIgnoredClipboardFileIDs*2 {
		compacted := make([]string, 0, len(s.ignoredClipFileIDs))
		for _, entry := range s.ignoredClipFileOrder {
			if _, ok := s.ignoredClipFileIDs[entry]; ok {
				compacted = append(compacted, entry)
			}
		}
		s.ignoredClipFileOrder = compacted
	}
	s.ignoredClipFileIDs[id] = struct{}{}
	s.ignoredClipFileOrder = append(s.ignoredClipFileOrder, id)
}

func (s *liveSession) matchIgnoredClipboardFileFrame(data []byte) bool {
	s.fileMu.Lock()
	hasIgnored := len(s.ignoredClipFileIDs) > 0
	s.fileMu.Unlock()
	if !hasIgnored {
		return false
	}
	kind, _, complete, cancel, id, _, _, err := filetransfer.Decode(data)
	if err != nil {
		return false
	}
	var targetID string
	var consume bool
	switch kind {
	case "chunk":
		targetID = id
	case "complete":
		targetID = complete.ID
		consume = true
	case "cancel":
		targetID = cancel.ID
		consume = true
	default:
		return false
	}
	if targetID == "" {
		return false
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if _, ok := s.ignoredClipFileIDs[targetID]; !ok {
		return false
	}
	if consume {
		delete(s.ignoredClipFileIDs, targetID)
	}
	return true
}

func (s *liveSession) clipboardLoopWithBackend(backend clipboard.Backend, interval time.Duration) {
	if backend == nil {
		return
	}
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	counter, hasCounter := backend.(clipboard.ChangeCounter)
	var lastChange uint64
	var hasLastChange bool
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
		}
		s.pollClipboardOnce(backend, counter, hasCounter, &lastChange, &hasLastChange)
	}
}

func (s *liveSession) pollClipboardOnce(backend clipboard.Backend, counter clipboard.ChangeCounter, hasCounter bool, lastChange *uint64, hasLastChange *bool) {
	if backend == nil {
		return
	}
	clipboardCh := s.clipboardChannel()
	perms := s.currentPermissions()
	if s.agentOnly || s.shellOnly || s.filesOnly || !perms.Clipboard || !s.clipboardEnabled.Load() || clipboardCh == nil || clipboardCh.BufferedAmount() > 2<<20 {
		return
	}
	var seq uint64
	var validSeq bool
	if hasCounter && counter != nil {
		seq, validSeq = counter.ChangeCount()
		if validSeq && hasLastChange != nil && *hasLastChange && lastChange != nil && seq == *lastChange {
			return
		}
	}
	kind, data, err := backend.Read()
	if validSeq && lastChange != nil && hasLastChange != nil {
		*lastChange, *hasLastChange = seq, true
	}
	if err != nil || len(data) == 0 || len(data) > clipboard.MaxBytes {
		return
	}
	if kind == clipboard.KindFiles {
		// Never auto-upload host clipboard files in background. Record the
		// hash so unchanged file selections are skipped on later ticks.
		sum := clipboardHash(kind, data)
		s.clipboardMu.Lock()
		s.clipboardHash = sum
		s.clipboardMu.Unlock()
		return
	}
	if err := clipboard.ValidateWire(kind, data); err != nil {
		return
	}
	sum := clipboardHash(kind, data)
	s.clipboardMu.Lock()
	same := sum == s.clipboardHash
	s.clipboardMu.Unlock()
	if same {
		return
	}
	perms = s.currentPermissions()
	if s.agentOnly || s.shellOnly || s.filesOnly || !perms.Clipboard || !s.clipboardEnabled.Load() {
		return
	}
	if err := clipboardCh.Send(session.EncodeFrame(byte(kind), data)); err != nil {
		return
	}
	s.clipboardMu.Lock()
	s.clipboardHash = sum
	s.clipboardMu.Unlock()
}

func (s *liveSession) handleClipboardWithBackend(data []byte, backend clipboard.Backend) {
	if backend == nil || s.agentOnly || s.shellOnly || s.filesOnly || !s.currentPermissions().Clipboard || !s.clipboardEnabled.Load() {
		return
	}
	rawKind, payload, err := session.DecodeFrame(data)
	if err != nil {
		return
	}
	kind := clipboard.Kind(rawKind)
	if err := clipboard.ValidateWire(kind, payload); err != nil {
		return
	}
	s.clipboardMu.Lock()
	s.clipboardHash = clipboardHash(kind, payload)
	s.clipboardMu.Unlock()
	if err := backend.Write(kind, payload); err != nil && s.agent != nil && s.agent.log != nil {
		s.agent.log.Debug("clipboard write", "err", err)
	}
}
