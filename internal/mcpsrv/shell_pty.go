package mcpsrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxPTYBufferBytes     = 256 << 10 // 256 KiB rolling PTY ring buffer
	defaultPTYWriteWaitMs = 200
	maxPTYWriteWaitMs     = 10000
	maxPTYReadWaitMs      = 15000
	defaultPTYInitWaitMs  = 250
	maxPTYInitWaitMs      = 5000
)

func (s *mcpSession) appendPTYBytesLocked(raw []byte) {
	if len(raw) == 0 {
		return
	}
	s.termBuf = append(s.termBuf, raw...)
	if len(s.termBuf) > maxPTYBufferBytes {
		trim := len(s.termBuf) - maxPTYBufferBytes
		s.termBuf = append([]byte(nil), s.termBuf[trim:]...)
		s.termBufBase += int64(trim)
	}
}

func (s *mcpSession) readPTYDeltaLocked(fromStart bool, stripANSI bool) (output string, dropped int64, cursor int64) {
	endPos := s.termBufBase + int64(len(s.termBuf))
	startPos := s.termReadCursor
	if fromStart {
		startPos = s.termBufBase
	}
	if startPos < s.termBufBase {
		dropped = s.termBufBase - startPos
		startPos = s.termBufBase
	}
	if startPos > endPos {
		startPos = endPos
	}
	sliceStart := int(startPos - s.termBufBase)
	raw := string(s.termBuf[sliceStart:])
	s.termReadCursor = endPos
	if stripANSI {
		raw = ansiEscapeRe.ReplaceAllString(raw, "")
	}
	return raw, dropped, endPos
}

func stripANSIDefault(flag *bool) bool {
	if flag == nil {
		return true
	}
	return *flag
}

func (b *LiveBackend) ShellStart(ctx context.Context, req ShellStartRequest) (ShellStartResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindShell, true)
	if err != nil {
		return ShellStartResponse{}, err
	}
	if s.viewOnly {
		return ShellStartResponse{}, errors.New("session is view-only; starting an interactive shell is disabled")
	}
	if s.kind != protocol.SessionKindShell && !s.isDesktopLike() {
		return ShellStartResponse{}, fmt.Errorf("deskpeer_shell_start requires a 'shell', 'desktop', or 'omni' session (current kind: %s)", s.kind)
	}
	if s.terminalSendFn == nil {
		if err := s.waitForChannelOpen(ctx, s.channels.Terminal, "terminal", 3*time.Second); err != nil {
			return ShellStartResponse{}, err
		}
	}

	cols, rows := protocol.ClampTerminalSize(req.Cols, req.Rows)
	if req.Cols <= 0 {
		cols = 140
	}
	if req.Rows <= 0 {
		rows = 40
	}
	termID := "pty-" + protocol.NewID()[:10]

	s.termExecMu.Lock()
	defer s.termExecMu.Unlock()

	waitReadyCh := make(chan struct{})
	s.termMu.Lock()
	s.termID = termID
	s.termReady = false
	s.termReadyCh = waitReadyCh
	s.termLastErr = ""
	s.termExitCode = 0
	s.termCols = cols
	s.termRows = rows
	s.termOutput.Reset()
	s.termBuf = nil
	s.termBufBase = 0
	s.termReadCursor = 0
	s.termMu.Unlock()

	clearPendingStart := func() {
		s.termMu.Lock()
		if s.termID == termID {
			s.termID = ""
		}
		if s.termReadyCh == waitReadyCh {
			s.termReadyCh = nil
		}
		s.termReady = false
		s.termMu.Unlock()
	}

	openMsg, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOpen,
		RequestID: termID,
		Cols:      cols,
		Rows:      rows,
		Cwd:       strings.TrimSpace(req.Cwd),
		ShellID:   strings.TrimSpace(req.ShellID),
	})
	if err := s.sendTerminalText(ctx, string(openMsg)); err != nil {
		clearPendingStart()
		return ShellStartResponse{}, fmt.Errorf("start interactive PTY: %w", err)
	}

	readyCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	select {
	case <-waitReadyCh:
		s.termMu.Lock()
		nowReady := s.termReady
		lastErr := s.termLastErr
		activeShell := s.termActiveShell
		s.termMu.Unlock()
		if !nowReady {
			clearPendingStart()
			if lastErr == "" {
				lastErr = "remote PTY failed to start"
			}
			return ShellStartResponse{}, errors.New(lastErr)
		}
		initWait := req.InitialWaitMs
		if initWait <= 0 {
			initWait = defaultPTYInitWaitMs
		} else if initWait > maxPTYInitWaitMs {
			initWait = maxPTYInitWaitMs
		}
		_ = sleepWithContext(ctx, time.Duration(initWait)*time.Millisecond)
		s.termMu.Lock()
		out, _, _ := s.readPTYDeltaLocked(false, stripANSIDefault(req.StripANSI))
		alive := s.termReady
		s.termMu.Unlock()
		return ShellStartResponse{
			OK:        true,
			TermID:    termID,
			SessionID: s.id,
			Shell:     activeShell,
			Cols:      cols,
			Rows:      rows,
			Alive:     alive,
			Output:    out,
		}, nil
	case <-s.doneCh():
		clearPendingStart()
		return ShellStartResponse{}, errors.New("remote session disconnected while starting interactive PTY")
	case <-readyCtx.Done():
		clearPendingStart()
		return ShellStartResponse{}, errors.New("interactive PTY failed to become ready in time")
	}
}

func (b *LiveBackend) ShellWrite(ctx context.Context, req ShellWriteRequest) (ShellReadResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindShell, true)
	if err != nil {
		return ShellReadResponse{}, err
	}
	if s.viewOnly {
		return ShellReadResponse{}, errors.New("session is view-only; writing to interactive shell is disabled")
	}

	s.termExecMu.Lock()
	defer s.termExecMu.Unlock()

	s.termMu.Lock()
	activeTermID := s.termID
	ready := s.termReady
	curCols := s.termCols
	curRows := s.termRows
	s.termMu.Unlock()

	termID := strings.TrimSpace(req.TermID)
	if termID == "" {
		termID = activeTermID
	}
	if !ready || activeTermID == "" {
		return ShellReadResponse{}, errors.New("no active interactive PTY on this session; call deskpeer_shell_start first")
	}
	if termID != activeTermID {
		return ShellReadResponse{}, fmt.Errorf("term_id %q does not match active PTY %q on session %s", termID, activeTermID, s.id)
	}

	if req.Cols > 0 || req.Rows > 0 {
		wantCols := req.Cols
		if wantCols <= 0 {
			wantCols = curCols
			if wantCols <= 0 {
				wantCols = 140
			}
		}
		wantRows := req.Rows
		if wantRows <= 0 {
			wantRows = curRows
			if wantRows <= 0 {
				wantRows = 40
			}
		}
		cols, rows := protocol.ClampTerminalSize(wantCols, wantRows)
		resizeMsg, _ := json.Marshal(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgResize,
			RequestID: termID,
			Cols:      cols,
			Rows:      rows,
		})
		if err := s.sendTerminalText(ctx, string(resizeMsg)); err != nil {
			return ShellReadResponse{}, fmt.Errorf("resize PTY: %w", err)
		}
		s.termMu.Lock()
		s.termCols = cols
		s.termRows = rows
		s.termMu.Unlock()
	}

	payload := req.Input
	switch strings.ToLower(strings.TrimSpace(req.Signal)) {
	case "":
	case "ctrl_c", "sigint", "interrupt":
		payload += "\x03"
	case "ctrl_d", "eof":
		payload += "\x04"
	case "ctrl_z", "sigtstp":
		payload += "\x1a"
	default:
		return ShellReadResponse{}, fmt.Errorf("unsupported signal %q (supported: ctrl_c, ctrl_d, ctrl_z)", req.Signal)
	}
	if req.SendEnter {
		if strings.EqualFold(s.device.Platform, "windows") {
			payload += "\r\n"
		} else {
			payload += "\n"
		}
	}
	if payload != "" {
		inputMsg, _ := json.Marshal(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgInput,
			RequestID: termID,
			Data:      protocol.EncodeTerminalData([]byte(payload)),
		})
		if err := s.sendTerminalText(ctx, string(inputMsg)); err != nil {
			return ShellReadResponse{}, fmt.Errorf("write PTY input: %w", err)
		}
	}

	waitMs := defaultPTYWriteWaitMs
	if req.WaitMs != nil {
		waitMs = *req.WaitMs
	}
	if waitMs < 0 {
		waitMs = 0
	} else if waitMs > maxPTYWriteWaitMs {
		waitMs = maxPTYWriteWaitMs
	}
	if waitMs > 0 {
		_ = sleepWithContext(ctx, time.Duration(waitMs)*time.Millisecond)
	}

	s.termMu.Lock()
	out, dropped, cursor := s.readPTYDeltaLocked(false, stripANSIDefault(req.StripANSI))
	alive := s.termReady
	exitCode := s.termExitCode
	s.termMu.Unlock()

	return ShellReadResponse{
		OK:           true,
		TermID:       termID,
		SessionID:    s.id,
		Alive:        alive,
		ExitCode:     exitCode,
		Output:       out,
		DroppedBytes: dropped,
		Cursor:       cursor,
	}, nil
}

func (b *LiveBackend) ShellRead(ctx context.Context, req ShellReadRequest) (ShellReadResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindShell, false)
	if err != nil {
		return ShellReadResponse{}, err
	}

	s.termMu.Lock()
	activeTermID := s.termID
	s.termMu.Unlock()

	termID := strings.TrimSpace(req.TermID)
	if termID == "" {
		termID = activeTermID
	}
	if activeTermID == "" {
		return ShellReadResponse{}, errors.New("no interactive PTY has been started on this session")
	}
	if termID != activeTermID {
		return ShellReadResponse{}, fmt.Errorf("term_id %q does not match active PTY %q on session %s", termID, activeTermID, s.id)
	}

	waitMs := req.WaitMs
	if waitMs < 0 {
		waitMs = 0
	} else if waitMs > maxPTYReadWaitMs {
		waitMs = maxPTYReadWaitMs
	}
	strip := stripANSIDefault(req.StripANSI)

	if waitMs > 0 && !req.FromStart {
		deadline := time.NewTimer(time.Duration(waitMs) * time.Millisecond)
		defer deadline.Stop()
		for {
			s.termMu.Lock()
			hasUnread := s.termBufBase+int64(len(s.termBuf)) > s.termReadCursor
			alive := s.termReady
			s.termMu.Unlock()
			if hasUnread || !alive {
				break
			}
			select {
			case <-s.termNotifyCh:
			case <-deadline.C:
				goto collect
			case <-s.doneCh():
				goto collect
			case <-ctx.Done():
				return ShellReadResponse{}, ctx.Err()
			}
		}
	}

collect:
	s.termMu.Lock()
	out, dropped, cursor := s.readPTYDeltaLocked(req.FromStart, strip)
	alive := s.termReady
	exitCode := s.termExitCode
	s.termMu.Unlock()

	return ShellReadResponse{
		OK:           true,
		TermID:       termID,
		SessionID:    s.id,
		Alive:        alive,
		ExitCode:     exitCode,
		Output:       out,
		DroppedBytes: dropped,
		Cursor:       cursor,
	}, nil
}

func (b *LiveBackend) ShellClose(ctx context.Context, req ShellCloseRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindShell, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; closing interactive shell is disabled")
	}
	s.termExecMu.Lock()
	defer s.termExecMu.Unlock()

	s.termMu.Lock()
	activeTermID := s.termID
	s.termMu.Unlock()

	termID := strings.TrimSpace(req.TermID)
	if termID == "" {
		termID = activeTermID
	}
	if termID == "" {
		return map[string]any{"ok": true, "session_id": s.id, "closed": false}, nil
	}
	if activeTermID != "" && termID != activeTermID {
		return nil, fmt.Errorf("term_id %q does not match active PTY %q on session %s", termID, activeTermID, s.id)
	}

	closeMsg, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgClose,
		RequestID: termID,
	})
	_ = s.sendTerminalText(ctx, string(closeMsg))

	s.termMu.Lock()
	s.termReady = false
	s.termID = ""
	s.termMu.Unlock()
	select {
	case s.termNotifyCh <- struct{}{}:
	default:
	}

	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"term_id":    termID,
		"closed":     true,
	}, nil
}
