package agentapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/winlock"
)

const hostClipboardStagingKeep = 4

type hostClipboardPasteState struct {
	mu               sync.Mutex
	offerID          string
	offerPaths       []string
	collector        filetransfer.ClipboardPasteBatch
	clipboardBackend clipboard.Backend
}

func (s *liveSession) hostClipboardBackend() clipboard.Backend {
	if s != nil {
		s.clipPaste.mu.Lock()
		b := s.clipPaste.clipboardBackend
		s.clipPaste.mu.Unlock()
		if b != nil {
			return b
		}
	}
	return clipboard.New()
}

func (s *liveSession) cancelIncomingClipboardPaste() {
	if s == nil {
		return
	}
	s.clipPaste.mu.Lock()
	s.clipPaste.offerID = ""
	s.clipPaste.offerPaths = nil
	s.clipPaste.mu.Unlock()

	s.fileMu.Lock()
	rx := s.fileRx
	s.fileMu.Unlock()
	if rx != nil {
		_ = winlock.WithActiveConsoleUserFS(func() error {
			rx.CancelAllClipboardPaste()
			return nil
		})
	}
}

func (s *liveSession) publishHostClipboardFilesOffer(encodedFiles []byte) {
	if s == nil || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	perms := s.currentPermissions()
	if !perms.Clipboard || !perms.Files || !s.clipboardEnabled.Load() {
		return
	}
	control := s.controlChannel()
	if control == nil {
		return
	}
	paths, err := clipboard.DecodeFiles(encodedFiles)
	if err != nil || len(paths) == 0 {
		return
	}

	var meta []protocol.ClipboardFileMeta
	var total int64
	var validPaths []string
	_ = winlock.WithActiveConsoleUserFS(func() error {
		for _, p := range paths {
			if len(validPaths) >= clipboard.MaxFiles {
				break
			}
			info, serr := os.Lstat(p)
			if serr != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if winlock.IsRunningAsSystem() {
				if rerr := winlock.RejectReparsePointPath(p); rerr != nil {
					continue
				}
			}
			if !info.Mode().IsRegular() && !info.IsDir() {
				continue
			}
			name := filepath.Base(p)
			if safe, nerr := filetransfer.SafeName(name); nerr == nil {
				name = safe
			} else {
				continue
			}
			var sz int64
			if info.Mode().IsRegular() {
				sz = info.Size()
				total += sz
			} else if _, dirBytes, cerr := filetransfer.CollectClipboardPasteItems([]string{p}); cerr == nil {
				sz = dirBytes
				total += sz
			}
			validPaths = append(validPaths, p)
			meta = append(meta, protocol.ClipboardFileMeta{
				Name:  name,
				Size:  sz,
				IsDir: info.IsDir(),
			})
		}
		return nil
	})
	if len(validPaths) == 0 {
		return
	}

	offerID := protocol.NewID()
	s.clipPaste.mu.Lock()
	s.clipPaste.offerID = offerID
	s.clipPaste.offerPaths = validPaths
	s.clipPaste.mu.Unlock()

	_ = session.SendControl(control, protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesOffer,
		ClipboardOfferID: offerID,
		ClipboardFiles:   meta,
		FileCount:        len(meta),
		Total:            total,
	})
}

func (s *liveSession) sendClipboardFilesAccept(batchID string, accepted bool, msg string) {
	control := s.controlChannel()
	if control == nil {
		return
	}
	en := accepted
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesAccept,
		ClipboardBatchID: batchID,
		Enabled:          &en,
		Message:          msg,
	})
}

func (s *liveSession) sendClipboardFilesReady(batchID string, ok bool, msg string) {
	control := s.controlChannel()
	if control == nil {
		return
	}
	en := ok
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesReady,
		ClipboardBatchID: batchID,
		Enabled:          &en,
		Message:          msg,
	})
}

func (s *liveSession) handleControlClipboardFilesPrepare(msg protocol.ControlMessage) {
	batchID := strings.TrimSpace(msg.ClipboardBatchID)
	if !filetransfer.IsValidHex32(batchID) {
		s.sendClipboardFilesAccept(batchID, false, "invalid clipboard batch id")
		return
	}
	perms := s.currentPermissions()
	if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || !perms.Clipboard || !perms.Files || !s.clipboardEnabled.Load() {
		s.sendClipboardFilesAccept(batchID, false, "clipboard or file transfer permission is disabled")
		return
	}
	if !clipboard.SupportsFiles() {
		s.sendClipboardFilesAccept(batchID, false, "file clipboard is unsupported on remote platform")
		return
	}
	if !s.filesReady.Load() {
		s.sendClipboardFilesAccept(batchID, false, "file channel is not ready")
		return
	}
	if msg.Total < 0 || msg.Total > filetransfer.MaxClipboardBatchBytes || msg.FileCount > filetransfer.MaxClipboardPasteFiles {
		s.sendClipboardFilesAccept(batchID, false, "clipboard files exceed transfer limit")
		return
	}
	receiver, err := s.getOrCreateFileReceiver()
	if err != nil {
		s.sendClipboardFilesAccept(batchID, false, err.Error())
		return
	}
	baseDir := downloadDir()
	err = winlock.WithActiveConsoleUserFS(func() error {
		stageDir, serr := filetransfer.ClipboardStagingDir(baseDir, batchID)
		if serr != nil {
			return serr
		}
		filetransfer.PruneClipboardStagingDirs(baseDir, hostClipboardStagingKeep)
		return receiver.AuthorizeClipboardPasteBatch(batchID, stageDir)
	})
	if err != nil {
		s.sendClipboardFilesAccept(batchID, false, err.Error())
		return
	}
	s.sendClipboardFilesAccept(batchID, true, "")
}

func (s *liveSession) handleControlClipboardFilesPull(msg protocol.ControlMessage) {
	offerID := strings.TrimSpace(msg.ClipboardOfferID)
	batchID := strings.TrimSpace(msg.ClipboardBatchID)
	if offerID == "" || !filetransfer.IsValidHex32(batchID) {
		return
	}
	perms := s.currentPermissions()
	if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || !perms.Clipboard || !perms.Files || !s.clipboardEnabled.Load() || !s.filesReady.Load() {
		return
	}
	s.clipPaste.mu.Lock()
	var paths []string
	if s.clipPaste.offerID == offerID && len(s.clipPaste.offerPaths) > 0 {
		paths = append([]string(nil), s.clipPaste.offerPaths...)
	}
	s.clipPaste.mu.Unlock()
	if len(paths) == 0 {
		return
	}
	s.startClipboardPasteUpload(batchID, paths)
}

func (s *liveSession) startClipboardPasteUpload(batchID string, paths []string) {
	ctx, cancel := context.WithCancel(context.Background())
	s.clipboardFileMu.Lock()
	previous := s.clipboardFileCancel
	seq := s.clipboardFileSeq + 1
	s.clipboardFileSeq = seq
	s.clipboardFileCancel = cancel
	s.clipboardFileMu.Unlock()
	if previous != nil {
		previous()
	}
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		defer func() {
			s.clipboardFileMu.Lock()
			if s.clipboardFileSeq == seq {
				s.clipboardFileCancel = nil
			}
			s.clipboardFileMu.Unlock()
			cancel()
		}()
		s.sendClipboardPasteBatch(ctx, batchID, paths)
	}()
}

func (s *liveSession) sendClipboardPasteBatch(ctx context.Context, batchID string, paths []string) {
	s.sendFilesMu.Lock()
	defer s.sendFilesMu.Unlock()
	filesCh := s.filesChannel()
	perms := s.currentPermissions()
	if ctx.Err() != nil || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || !perms.Clipboard || !s.clipboardEnabled.Load() || !perms.Files || !s.filesReady.Load() || filesCh == nil {
		return
	}
	var items []filetransfer.TransferItem
	var totalBytes int64
	collectErr := winlock.WithActiveConsoleUserFS(func() error {
		var cerr error
		items, totalBytes, cerr = filetransfer.CollectClipboardPasteItems(paths)
		return cerr
	})
	if collectErr != nil {
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("clipboard paste collect failed", "err", collectErr)
		}
		return
	}
	s.setOutgoingFileActive(true)
	defer s.setOutgoingFileActive(false)
	err := filetransfer.SendCollectedClipboardPasteBatchWithOpener(
		ctx.Done(),
		batchID,
		items,
		totalBytes,
		s.openUserFileSafe,
		filesCh.Send,
		filesCh.BufferedAmount,
		func(event filetransfer.Event) {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("clipboard paste send progress", "name", event.Manifest.Name, "sent", event.Sent, "total", event.Total)
			}
		},
	)
	if err != nil && ctx.Err() == nil && s.agent != nil && s.agent.log != nil {
		s.agent.log.Warn("clipboard paste send failed", "err", err)
	}
}

func (s *liveSession) handleCompletedClipboardPasteEvent(receiver *filetransfer.Receiver, event filetransfer.Event) {
	batchID := event.Manifest.BatchID
	stageDir := ""
	if receiver != nil {
		stageDir = receiver.ClipboardPasteStageDir(batchID)
	}
	paths, ready := s.clipPaste.collector.Add(event, stageDir)
	if !ready {
		return
	}
	perms := s.currentPermissions()
	if !perms.Clipboard || !perms.Files || !s.clipboardEnabled.Load() {
		s.sendClipboardFilesReady(batchID, false, "clipboard or file transfer permission is disabled")
		return
	}
	if err := s.writeHostClipboardFiles(paths); err != nil {
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("write host clipboard paste files failed", "err", err)
		}
		s.sendClipboardFilesReady(batchID, false, err.Error())
		return
	}
	s.sendClipboardFilesReady(batchID, true, "")
	s.addHostAudit("file", fmt.Sprintf("剪贴板已就绪 %d 个文件/文件夹", len(paths)))
	s.publishHostPresence()
}

func (s *liveSession) writeHostClipboardFiles(paths []string) error {
	data, err := clipboard.EncodeFiles(paths)
	if err != nil {
		return err
	}
	// Match pollClipboardOnce hash (clipboardHash(KindFiles, data)) so the
	// next clipboard tick does not echo this batch back as a new host offer.
	sum := clipboardHash(clipboard.KindFiles, data)
	s.clipboardMu.Lock()
	s.clipboardHash = sum
	s.clipboardMu.Unlock()
	return s.hostClipboardBackend().Write(clipboard.KindFiles, data)
}
