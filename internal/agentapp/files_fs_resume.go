package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const fsResumeQueryTimeout = 5 * time.Second

var errResumeProbeTransient = errors.New("resume probe did not complete")

func (s *liveSession) setFSRemoteCaps(caps []string) {
	if s == nil {
		return
	}
	s.fsMu.Lock()
	s.fsRemoteCaps = append([]string(nil), caps...)
	s.fsMu.Unlock()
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
	s.fsResumeMu.Lock()
	for reqID, ch := range s.fsResumeWaiters {
		close(ch)
		delete(s.fsResumeWaiters, reqID)
	}
	s.fsResumeMu.Unlock()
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
		var activeKeys map[string]struct{}
		s.fileMu.Lock()
		if s.fileRx != nil {
			activeKeys = s.fileRx.ActiveResumeKeys()
		}
		s.fileMu.Unlock()
		filetransfer.SweepStaleResumes(baseDir, time.Now(), filetransfer.ResumeTTL, activeKeys)
		res, rerr = filetransfer.ProbeResumeWithActiveKeys(baseDir, req.RelPath, req.Name, req.FileSize, req.Fingerprint, activeKeys)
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
	if s == nil || strings.TrimSpace(msg.RequestID) == "" {
		return
	}
	s.fsResumeMu.Lock()
	ch, ok := s.fsResumeWaiters[msg.RequestID]
	if ok {
		delete(s.fsResumeWaiters, msg.RequestID)
	}
	s.fsResumeMu.Unlock()
	if ok {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (s *liveSession) queryResumeFromController(ctx context.Context, transferID, name, relPath string, size int64, fingerprint string) (filetransfer.ResumeProbeResult, error) {
	if s == nil || !s.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return filetransfer.ResumeProbeResult{}, nil
	}
	reqID := protocol.NewID()
	ch := make(chan filetransfer.FSMessage, 1)
	s.fsResumeMu.Lock()
	if s.fsResumeWaiters == nil {
		s.fsResumeWaiters = make(map[string]chan filetransfer.FSMessage)
	}
	s.fsResumeWaiters[reqID] = ch
	s.fsResumeMu.Unlock()

	cleanup := func() {
		s.fsResumeMu.Lock()
		delete(s.fsResumeWaiters, reqID)
		s.fsResumeMu.Unlock()
	}

	if err := s.sendFSMessage(filetransfer.FSMessage{
		Type:        filetransfer.FSMsgResumeQuery,
		RequestID:   reqID,
		TransferID:  transferID,
		Name:        name,
		RelPath:     relPath,
		FileSize:    size,
		Fingerprint: fingerprint,
	}); err != nil {
		cleanup()
		return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: %v", errResumeProbeTransient, err)
	}

	timer := time.NewTimer(fsResumeQueryTimeout)
	defer timer.Stop()
	select {
	case ack, ok := <-ch:
		if !ok {
			return filetransfer.ResumeProbeResult{}, errResumeProbeTransient
		}
		if !ack.OK {
			if strings.EqualFold(strings.TrimSpace(ack.ErrorCode), "resume_conflict") {
				return filetransfer.ResumeProbeResult{}, filetransfer.ErrResumeConflict
			}
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = ack.ErrorCode
			}
			return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: %s", errResumeProbeTransient, msg)
		}
		if !filetransfer.IsValidResumeKey(ack.ResumeKey) {
			return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: invalid resume key", errResumeProbeTransient)
		}
		return filetransfer.ResumeProbeResult{
			ResumeKey:    ack.ResumeKey,
			ResumeOffset: ack.ResumeOffset,
			TailSHA256:   ack.TailSHA256,
		}, nil
	case <-ctx.Done():
		cleanup()
		return filetransfer.ResumeProbeResult{}, ctx.Err()
	case <-s.done:
		cleanup()
		return filetransfer.ResumeProbeResult{}, errResumeProbeTransient
	case <-timer.C:
		cleanup()
		return filetransfer.ResumeProbeResult{}, fmt.Errorf("%w: timeout", errResumeProbeTransient)
	}
}

func (s *liveSession) prepareDownloadSendOptions(ctx context.Context, opened *os.File, transferID, displayName, relPath string) (filetransfer.SendOptions, error) {
	opts := filetransfer.SendOptions{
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
	if !s.peerHasFSCap(filetransfer.FSCapLargeFiles) {
		opts.MaxFileSize = filetransfer.LegacyMaxFileSize
	}
	if !s.peerHasFSCap(filetransfer.FSCapStreamingSHA256) || opened == nil {
		return opts, nil
	}
	info, err := opened.Stat()
	if err != nil {
		return opts, nil
	}
	opts.StreamingSHA256 = true
	fp, fpErr := filetransfer.FastFingerprint(opened, info.Size())
	if fpErr != nil {
		return opts, nil
	}
	opts.Fingerprint = fp
	if info.Size() == 0 || !s.peerHasFSCap(filetransfer.FSCapResumeV1) {
		return opts, nil
	}
	probe, probeErr := s.queryResumeFromController(ctx, transferID, displayName, relPath, info.Size(), fp)
	if probeErr != nil {
		return opts, probeErr
	}
	opts.ResumeKey = probe.ResumeKey
	if probe.ResumeOffset > 0 && probe.ResumeOffset < info.Size() && probe.TailSHA256 != "" {
		if srcTail, terr := filetransfer.TailSHA256(opened, probe.ResumeOffset); terr == nil && strings.EqualFold(srcTail, probe.TailSHA256) {
			opts.ResumeOffset = probe.ResumeOffset
		}
	}
	return opts, nil
}
