package agentapp

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

func (s *liveSession) setFSRemoteCaps(caps []string) {
	if s == nil {
		return
	}
	s.fsMu.Lock()
	s.fsRemoteCaps = append([]string(nil), caps...)
	s.fsMu.Unlock()
}

func (s *liveSession) fsRemoteCapsSnapshot() []string {
	if s == nil {
		return nil
	}
	s.fsMu.Lock()
	caps := append([]string(nil), s.fsRemoteCaps...)
	s.fsMu.Unlock()
	return caps
}

func (s *liveSession) peerHasFSCap(capName string) bool {
	if s == nil {
		return false
	}
	s.fsMu.Lock()
	caps := s.fsRemoteCaps
	s.fsMu.Unlock()
	return filetransfer.HasCapability(caps, capName)
}

func (s *liveSession) failAllFSResumeWaiters() {
	if s == nil {
		return
	}
	s.fsResumeBroker.FailAll()
}

func (s *liveSession) flushFileReceiverOnDisconnect() {
	if s == nil {
		return
	}
	s.fileMu.Lock()
	clear(s.incomingFileIDs)
	rx := s.fileRx
	s.fileRx = nil
	s.fileMu.Unlock()
	s.setIncomingFileActive(false)
	if rx != nil {
		_ = winlock.WithActiveConsoleUserFS(func() error {
			return rx.Close()
		})
	}
}

func (s *liveSession) handleFSResumeQuery(req filetransfer.FSMessage) {
	var (
		res filetransfer.ResumeProbeResult
		err error
	)
	err = winlock.WithActiveConsoleUserFS(func() error {
		baseDir, rerr := s.resolveAgentUploadDestDir(filetransfer.Manifest{DestDir: req.DestDir})
		if rerr != nil {
			return rerr
		}
		if strings.TrimSpace(baseDir) == "" {
			baseDir = downloadDir()
		}
		rx, rxErr := s.getOrCreateFileReceiver()
		if rxErr != nil {
			return rxErr
		}
		rx.SweepStaleResumes(baseDir, time.Now(), filetransfer.ResumeTTL)
		res, rerr = rx.ProbeResume(baseDir, req.RelPath, req.Name, req.FileSize, req.Fingerprint)
		return rerr
	})
	if err != nil {
		errCode := ""
		if errors.Is(err, filetransfer.ErrResumeConflict) {
			errCode = "resume_conflict"
		}
		_ = s.sendFSMessage(filetransfer.FSMessage{
			Type:       filetransfer.FSMsgResumeAck,
			RequestID:  req.RequestID,
			TransferID: req.TransferID,
			OK:         false,
			Error:      err.Error(),
			ErrorCode:  errCode,
		})
		return
	}
	_ = s.sendFSMessage(filetransfer.FSMessage{
		Type:         filetransfer.FSMsgResumeAck,
		RequestID:    req.RequestID,
		TransferID:   req.TransferID,
		OK:           true,
		ResumeKey:    res.ResumeKey,
		ResumeOffset: res.ResumeOffset,
		TailSHA256:   res.TailSHA256,
	})
}

func (s *liveSession) handleFSResumeAck(msg filetransfer.FSMessage) {
	if s == nil {
		return
	}
	s.fsResumeBroker.DeliverAck(msg)
}

func (s *liveSession) queryResumeFromController(ctx context.Context, transferID, name, relPath string, size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
	if s == nil || !s.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return filetransfer.ResumeProbeResult{}, nil
	}
	return s.fsResumeBroker.Query(ctx.Done(), s.done, filetransfer.FSMessage{
		RequestID:   protocol.NewID(),
		TransferID:  transferID,
		Name:        name,
		RelPath:     relPath,
		FileSize:    size,
		Fingerprint: fingerprint,
	}, s.sendFSMessage)
}

func (s *liveSession) prepareDownloadSendOptions(ctx context.Context, opened *os.File, transferID, displayName, relPath string) (filetransfer.SendOptions, error) {
	baseOpts := filetransfer.SendOptions{
		RelPath:    relPath,
		TransferID: transferID,
		CancelReason: func() string {
			s.fsMu.Lock()
			fsClosed := s.fsClosed
			s.fsMu.Unlock()
			if fsClosed || !s.filesReady.Load() {
				return filetransfer.CancelReasonDisconnect
			}
			select {
			case <-s.done:
				return filetransfer.CancelReasonDisconnect
			default:
			}
			return ""
		},
	}
	return filetransfer.PrepareStreamingSendOptions(
		opened,
		s.fsRemoteCapsSnapshot(),
		baseOpts,
		func(size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
			return s.queryResumeFromController(ctx, transferID, displayName, relPath, size, fingerprint)
		},
	)
}
