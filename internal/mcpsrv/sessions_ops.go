package mcpsrv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func (b *LiveBackend) Screenshot(ctx context.Context, req ScreenshotRequest) (ScreenshotResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return ScreenshotResponse{}, err
	}
	if !s.isDesktopLike() {
		return ScreenshotResponse{}, fmt.Errorf("deskpeer_screenshot requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	if req.CropX < 0 || req.CropY < 0 || req.CropW < 0 || req.CropH < 0 || ((req.CropW > 0) != (req.CropH > 0)) {
		return ScreenshotResponse{}, errors.New("crop_w and crop_h must both be positive (with crop_x, crop_y >= 0) when cropping")
	}

	reqID := "shot-" + protocol.NewID()[:12]
	waiter := make(chan screenshotOutcome, 1)
	s.mu.Lock()
	if s.shotWaiters == nil {
		s.shotWaiters = make(map[string]chan screenshotOutcome)
	}
	if s.shotReqMeta == nil {
		s.shotReqMeta = make(map[string]screenshotRequestMeta)
	}
	s.shotWaiters[reqID] = waiter
	s.shotReqMeta[reqID] = screenshotRequestMeta{
		cropped:    req.CropW > 0 && req.CropH > 0,
		cropX:      req.CropX,
		cropY:      req.CropY,
		cropW:      req.CropW,
		cropH:      req.CropH,
		drawCursor: req.DrawCursor,
		diffOnly:   req.DiffOnly,
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.shotWaiters, reqID)
		delete(s.shotReqMeta, reqID)
		delete(s.shotAssemblies, reqID)
		s.mu.Unlock()
	}()

	err = s.sendControlMessage(ctx, protocol.ControlMessage{
		Type:       protocol.ControlScreenshotRequest,
		RequestID:  reqID,
		MonitorID:  req.MonitorID,
		MaxWidth:   req.MaxWidth,
		Quality:    req.Quality,
		CropX:      req.CropX,
		CropY:      req.CropY,
		CropW:      req.CropW,
		CropH:      req.CropH,
		DrawCursor: req.DrawCursor,
		DiffOnly:   req.DiffOnly,
	})
	if err != nil {
		return ScreenshotResponse{}, fmt.Errorf("request screenshot: %w", err)
	}

	shotCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case out := <-waiter:
		return out.resp, out.err
	case <-s.doneCh():
		return ScreenshotResponse{}, errors.New("remote session disconnected while waiting for screenshot")
	case <-shotCtx.Done():
		return ScreenshotResponse{}, errors.New("screenshot timed out waiting for remote host (ensure remote DeskPeer supports screen.snapshot.request and screen permission is enabled)")
	}
}

func (b *LiveBackend) SelectMonitor(ctx context.Context, sessionID string, monitorID int) (map[string]any, error) {
	s, err := b.getSession(sessionID)
	if err != nil {
		return nil, err
	}
	if !s.isDesktopLike() {
		return nil, errors.New("deskpeer_select_monitor requires a 'desktop' or 'omni' session")
	}
	if monitorID <= 0 {
		return nil, errors.New("monitor_id must be a positive integer")
	}
	if err := s.sendControlMessage(ctx, protocol.ControlMessage{
		Type:      protocol.ControlSelectMonitor,
		MonitorID: monitorID,
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.activeMonitorID = monitorID
	s.mu.Unlock()
	select {
	case <-time.After(150 * time.Millisecond):
	case <-ctx.Done():
	}
	s.mu.Lock()
	monitors := append([]protocol.MonitorInfo(nil), s.monitors...)
	s.mu.Unlock()
	return map[string]any{"ok": true, "monitor_id": monitorID, "monitors": monitors}, nil
}

func (s *mcpSession) resolveCoords(x, y, px, py *float64) (float64, float64, error) {
	if x != nil && y != nil {
		return clamp01(*x), clamp01(*y), nil
	}
	if px != nil && py != nil {
		s.mu.Lock()
		w, h := s.lastShotWidth, s.lastShotHeight
		if w <= 0 || h <= 0 {
			w, h = s.monitorDimensionsLocked(0)
		}
		s.mu.Unlock()
		if w <= 0 || h <= 0 {
			return 0, 0, errors.New("pixel coordinates (px, py) require a prior deskpeer_screenshot or monitor metadata (or pass normalized x, y in 0..1)")
		}
		return clamp01(*px / float64(w)), clamp01(*py / float64(h)), nil
	}
	return 0, 0, errors.New("provide either normalized (x, y) in [0, 1] or pixel (px, py) coordinates")
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (s *mcpSession) sendInputEvent(ev input.Event) error {
	if s.viewOnly {
		return errors.New("session is view-only; input injection is disabled")
	}
	if err := ev.Validate(); err != nil {
		return err
	}
	if s.inputSendFn != nil {
		return s.inputSendFn(ev)
	}
	dc := s.channels.Input
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("input channel is not open")
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return dc.Send(payload)
}

func (b *LiveBackend) MouseMove(ctx context.Context, req MousePointRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	nx, ny, err := s.resolveCoords(req.X, req.Y, req.PX, req.PY)
	if err != nil {
		return err
	}
	return s.sendInputEvent(input.Event{Type: "mouse", Action: "move", X: nx, Y: ny})
}

func (b *LiveBackend) MouseClick(ctx context.Context, req MouseClickRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	nx, ny, err := s.resolveCoords(req.X, req.Y, req.PX, req.PY)
	if err != nil {
		return err
	}
	btn := normalizeButton(req.Button)
	clicks := req.Clicks
	if clicks <= 0 {
		clicks = 1
	} else if clicks > 3 {
		clicks = 3
	}
	mods := normalizeKeyList(req.Modifiers)
	for _, m := range mods {
		if err := s.sendInputEvent(keyEvent("down", m)); err != nil {
			return err
		}
	}
	defer func() {
		for i := len(mods) - 1; i >= 0; i-- {
			_ = s.sendInputEvent(keyEvent("up", mods[i]))
		}
	}()

	if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "move", X: nx, Y: ny}); err != nil {
		return err
	}
	for i := 0; i < clicks; i++ {
		if i > 0 {
			time.Sleep(45 * time.Millisecond)
		}
		if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "down", X: nx, Y: ny, Button: btn}); err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
		if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "up", X: nx, Y: ny, Button: btn}); err != nil {
			return err
		}
	}
	return nil
}

func (b *LiveBackend) MouseDrag(ctx context.Context, req MouseDragRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	sx, sy, err := s.resolveCoords(req.StartX, req.StartY, req.StartPX, req.StartPY)
	if err != nil {
		return fmt.Errorf("start coordinates: %w", err)
	}
	ex, ey, err := s.resolveCoords(req.EndX, req.EndY, req.EndPX, req.EndPY)
	if err != nil {
		return fmt.Errorf("end coordinates: %w", err)
	}
	btn := normalizeButton(req.Button)
	steps := req.Steps
	if steps <= 0 {
		steps = 10
	} else if steps > 40 {
		steps = 40
	}
	if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "move", X: sx, Y: sy}); err != nil {
		return err
	}
	if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "down", X: sx, Y: sy, Button: btn}); err != nil {
		return err
	}
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		nx := sx + (ex-sx)*t
		ny := sy + (ey-sy)*t
		time.Sleep(15 * time.Millisecond)
		if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "move", X: nx, Y: ny}); err != nil {
			_ = s.sendInputEvent(input.Event{Type: "mouse", Action: "up", X: nx, Y: ny, Button: btn})
			return err
		}
	}
	return s.sendInputEvent(input.Event{Type: "mouse", Action: "up", X: ex, Y: ey, Button: btn})
}

func (b *LiveBackend) MouseScroll(ctx context.Context, req MouseScrollRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	if req.DeltaY == 0 && req.DeltaX == 0 {
		return errors.New("delta_y or delta_x must be non-zero")
	}
	if (req.X != nil && req.Y != nil) || (req.PX != nil && req.PY != nil) {
		nx, ny, err := s.resolveCoords(req.X, req.Y, req.PX, req.PY)
		if err != nil {
			return err
		}
		if err := s.sendInputEvent(input.Event{Type: "mouse", Action: "move", X: nx, Y: ny}); err != nil {
			return err
		}
	}
	return s.sendInputEvent(input.Event{Type: "mouse", Action: "wheel", Delta: req.DeltaY, DeltaX: req.DeltaX})
}

func (b *LiveBackend) KeyboardType(ctx context.Context, req KeyboardTypeRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	if req.Text == "" && !req.PressEnter {
		return errors.New("text is required")
	}
	runes := []rune(req.Text)
	const chunkRunes = 256
	for start := 0; start < len(runes); start += chunkRunes {
		end := min(start+chunkRunes, len(runes))
		chunk := string(runes[start:end])
		if err := s.sendInputEvent(input.Event{Type: "text", Text: chunk}); err != nil {
			return err
		}
		if end < len(runes) {
			time.Sleep(15 * time.Millisecond)
		}
	}
	if req.PressEnter {
		if err := s.sendInputEvent(keyEvent("down", "enter")); err != nil {
			return err
		}
		time.Sleep(15 * time.Millisecond)
		if err := s.sendInputEvent(keyEvent("up", "enter")); err != nil {
			return err
		}
	}
	return nil
}

func (b *LiveBackend) KeyboardPress(ctx context.Context, req KeyboardPressRequest) error {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return err
	}
	key, mods, err := parseKeyCombo(req.Combo, req.Key, req.Modifiers)
	if err != nil {
		return err
	}
	for _, m := range mods {
		if err := s.sendInputEvent(keyEvent("down", m)); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.sendInputEvent(keyEvent("down", key)); err != nil {
		for i := len(mods) - 1; i >= 0; i-- {
			_ = s.sendInputEvent(keyEvent("up", mods[i]))
		}
		return err
	}
	time.Sleep(20 * time.Millisecond)
	_ = s.sendInputEvent(keyEvent("up", key))
	for i := len(mods) - 1; i >= 0; i-- {
		time.Sleep(10 * time.Millisecond)
		_ = s.sendInputEvent(keyEvent("up", mods[i]))
	}
	return nil
}

func (b *LiveBackend) SystemAction(ctx context.Context, sessionID, action string) error {
	s, err := b.getSession(sessionID)
	if err != nil {
		return err
	}
	if s.viewOnly {
		return errors.New("session is view-only; system actions are disabled")
	}
	action = strings.TrimSpace(action)
	if !protocol.IsValidSystemAction(action) {
		return fmt.Errorf("unsupported system action %q (supported: %s)", action, strings.Join(protocol.SupportedSystemActions(), ", "))
	}
	return s.sendControlMessage(ctx, protocol.ControlMessage{
		Type:   protocol.ControlSystemAction,
		Action: action,
	})
}

func (b *LiveBackend) ClipboardGet(_ context.Context, sessionID string) (map[string]any, error) {
	s, err := b.getSession(sessionID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	text := s.lastClipText
	at := s.lastClipAt
	s.mu.Unlock()
	res := map[string]any{
		"text": text,
	}
	if !at.IsZero() {
		res["updated_at"] = at.UTC().Format(time.RFC3339)
	}
	return res, nil
}

func (b *LiveBackend) ClipboardSet(ctx context.Context, sessionID, text string) error {
	s, err := b.getSession(sessionID)
	if err != nil {
		return err
	}
	if s.viewOnly {
		return errors.New("session is view-only; clipboard modification is disabled")
	}
	if err := s.waitForChannelOpen(ctx, s.channels.Clipboard, "clipboard", 3*time.Second); err != nil {
		return err
	}
	payload := []byte(text)
	h := sha256.New()
	h.Write([]byte{byte(clipboard.KindText)})
	h.Write(payload)
	hashHex := hex.EncodeToString(h.Sum(nil))
	ackCh := make(chan bool, 1)
	s.mu.Lock()
	s.clipAppliedCh[hashHex] = ackCh
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clipAppliedCh, hashHex)
		s.mu.Unlock()
	}()

	if err := session.SendBoundedFrame(s.channels.Clipboard, byte(clipboard.KindText), payload); err != nil {
		return fmt.Errorf("send clipboard: %w", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	select {
	case ok := <-ackCh:
		if !ok {
			return errors.New("remote host failed to apply clipboard")
		}
		return nil
	case <-s.doneCh():
		return errors.New("remote session disconnected")
	case <-waitCtx.Done():
		return nil // Host may be an older version without clipboard.applied ack; frame was delivered.
	}
}

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\r`)

func (s *mcpSession) isWindowsCmdShell(requestedShellID string) bool {
	s.termMu.Lock()
	active := strings.ToLower(strings.TrimSpace(s.termActiveShell))
	shells := append([]protocol.ShellProfile(nil), s.termShells...)
	s.termMu.Unlock()

	candidate := strings.ToLower(strings.TrimSpace(requestedShellID))
	if active != "" {
		candidate = active
	}
	if candidate != "" {
		if strings.Contains(candidate, "cmd") {
			return true
		}
		if strings.Contains(candidate, "pwsh") || strings.Contains(candidate, "powershell") || strings.Contains(candidate, "bash") || strings.Contains(candidate, "wsl") {
			return false
		}
	}
	for _, sp := range shells {
		if sp.IsDefault {
			idLower := strings.ToLower(sp.ID + " " + sp.Name + " " + sp.Path)
			if strings.Contains(idLower, "cmd") {
				return true
			}
			if strings.Contains(idLower, "pwsh") || strings.Contains(idLower, "powershell") {
				return false
			}
		}
	}
	return false
}

func (s *mcpSession) sendTerminalText(ctx context.Context, raw string) error {
	if s.terminalSendFn != nil {
		return s.terminalSendFn(raw)
	}
	if err := s.waitForChannelOpen(ctx, s.channels.Terminal, "terminal", 3*time.Second); err != nil {
		return err
	}
	return s.channels.Terminal.SendText(raw)
}

func (b *LiveBackend) ShellExec(ctx context.Context, req ShellExecRequest) (ShellExecResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindShell, true)
	if err != nil {
		return ShellExecResponse{}, err
	}
	if s.viewOnly {
		return ShellExecResponse{}, errors.New("session is view-only; shell execution is disabled")
	}
	if s.kind != protocol.SessionKindShell && !s.isDesktopLike() {
		return ShellExecResponse{}, fmt.Errorf("deskpeer_shell_exec requires a 'shell', 'desktop', or 'omni' session (current kind: %s)", s.kind)
	}
	cmdText := strings.TrimSpace(req.Command)
	if cmdText == "" {
		return ShellExecResponse{}, errors.New("command is required")
	}
	if s.terminalSendFn == nil {
		if err := s.waitForChannelOpen(ctx, s.channels.Terminal, "terminal", 3*time.Second); err != nil {
			return ShellExecResponse{}, err
		}
	}

	s.termExecMu.Lock()
	defer s.termExecMu.Unlock()

	s.termMu.Lock()
	isReady := s.termReady
	var waitReadyCh chan struct{}
	if !isReady {
		waitReadyCh = make(chan struct{})
		s.termReadyCh = waitReadyCh
		s.termLastErr = ""
	}
	s.termMu.Unlock()

	if !isReady {
		openMsg, _ := json.Marshal(protocol.TerminalMessage{
			Type:    protocol.TerminalMsgOpen,
			Cols:    160,
			Rows:    48,
			Cwd:     strings.TrimSpace(req.Cwd),
			ShellID: strings.TrimSpace(req.ShellID),
		})
		if err := s.sendTerminalText(ctx, string(openMsg)); err != nil {
			return ShellExecResponse{}, fmt.Errorf("open remote shell: %w", err)
		}
		readyCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		select {
		case <-waitReadyCh:
			s.termMu.Lock()
			nowReady := s.termReady
			lastErr := s.termLastErr
			s.termMu.Unlock()
			if !nowReady {
				if lastErr == "" {
					lastErr = "remote shell failed to open"
				}
				return ShellExecResponse{}, errors.New(lastErr)
			}
		case <-s.doneCh():
			return ShellExecResponse{}, errors.New("remote session disconnected while opening shell")
		case <-readyCtx.Done():
			return ShellExecResponse{}, errors.New("remote shell failed to become ready in time")
		}
		time.Sleep(250 * time.Millisecond)
	}

	// Drain banner/previous output before injecting sentinel-wrapped command.
	s.termMu.Lock()
	s.termOutput.Reset()
	s.termMu.Unlock()

	token := protocol.NewID()[:10]
	startMark := "__DPMCP_BEGIN_" + token + "__"
	endMark := "__DPMCP_END_" + token + "__"

	isWindows := strings.EqualFold(s.device.Platform, "windows")
	var wrapped string
	if isWindows {
		// Use separate CRLF lines so trailing comments (# or REM) never swallow the end sentinel.
		if s.isWindowsCmdShell(req.ShellID) {
			wrapped = fmt.Sprintf("echo %s\r\n%s\r\necho %s%%ERRORLEVEL%%\r\n", startMark, cmdText, endMark)
		} else {
			wrapped = fmt.Sprintf("Write-Output '%s'\r\n$LASTEXITCODE = 0\r\n%s\r\n$__dp_ec = if ($null -ne $LASTEXITCODE -and $LASTEXITCODE -ne 0) { $LASTEXITCODE } elseif ($?) { 0 } else { 1 }\r\nWrite-Output ('%s' + $__dp_ec)\r\n", startMark, cmdText, endMark)
		}
	} else {
		wrapped = fmt.Sprintf("printf '\\n%s\\n'\n%s\nprintf '\\n%s%%d\\n' \"$?\"\n", startMark, cmdText, endMark)
	}
	inputMsg, _ := json.Marshal(protocol.TerminalMessage{
		Type: protocol.TerminalMsgInput,
		Data: protocol.EncodeTerminalData([]byte(wrapped)),
	})
	started := time.Now()
	if err := s.sendTerminalText(ctx, string(inputMsg)); err != nil {
		return ShellExecResponse{}, fmt.Errorf("send shell command: %w", err)
	}

	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	} else if timeout > 300*time.Second {
		timeout = 300 * time.Second
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	parseOutput := func(raw string) (out string, exitCode int, done bool) {
		clean := ansiEscapeRe.ReplaceAllString(raw, "")
		// Find the echoed output marker (not the echoed input line). Requiring an
		// integer exit-code suffix after endMark prevents matching echoed cmd.exe
		// `%ERRORLEVEL%` input lines.
		lines := strings.Split(clean, "\n")
		startIdx := -1
		endIdx := -1
		code := 0
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == startMark {
				startIdx = i + 1
				continue
			}
			if startIdx >= 0 && strings.HasPrefix(trimmed, endMark) {
				suffix := strings.TrimSpace(strings.TrimPrefix(trimmed, endMark))
				if n, err := strconv.Atoi(suffix); err == nil {
					endIdx = i
					code = n
					break
				}
			}
		}
		if startIdx >= 0 && endIdx >= startIdx {
			return strings.TrimSpace(strings.Join(lines[startIdx:endIdx], "\n")), code, true
		}
		return strings.TrimSpace(clean), -1, false
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.termMu.Lock()
		snap := s.termOutput.String()
		stillReady := s.termReady
		exitCode := s.termExitCode
		lastErr := s.termLastErr
		s.termMu.Unlock()
		if out, code, done := parseOutput(snap); done {
			return ShellExecResponse{
				Output:     out,
				ExitCode:   code,
				DurationMs: time.Since(started).Milliseconds(),
			}, nil
		}
		if !stillReady {
			clean := strings.TrimSpace(ansiEscapeRe.ReplaceAllString(snap, ""))
			if clean == "" && lastErr != "" {
				return ShellExecResponse{}, errors.New(lastErr)
			}
			return ShellExecResponse{
				Output:     clean,
				ExitCode:   exitCode,
				DurationMs: time.Since(started).Milliseconds(),
			}, nil
		}
		select {
		case <-s.termNotifyCh:
		case <-ticker.C:
		case <-s.doneCh():
			return ShellExecResponse{}, errors.New("remote session disconnected during shell execution")
		case <-execCtx.Done():
			s.termMu.Lock()
			snap = s.termOutput.String()
			s.termMu.Unlock()
			clean := strings.TrimSpace(ansiEscapeRe.ReplaceAllString(snap, ""))
			return ShellExecResponse{
				Output:     clean,
				ExitCode:   -1,
				TimedOut:   true,
				DurationMs: time.Since(started).Milliseconds(),
			}, nil
		}
	}
}

func (s *mcpSession) sendFSAndWait(ctx context.Context, msg filetransfer.FSMessage) (filetransfer.FSMessage, error) {
	if s.fsSendFn == nil {
		if err := s.waitForChannelOpen(ctx, s.channels.FS, "fs", 3*time.Second); err != nil {
			return filetransfer.FSMessage{}, err
		}
	}
	if msg.RequestID == "" {
		msg.RequestID = "fs-" + protocol.NewID()[:12]
	}
	ch := make(chan filetransfer.FSMessage, 1)
	s.mu.Lock()
	if s.fsWaiters == nil {
		s.fsWaiters = make(map[string]chan filetransfer.FSMessage)
	}
	s.fsWaiters[msg.RequestID] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.fsWaiters, msg.RequestID)
		s.mu.Unlock()
	}()
	raw, err := filetransfer.EncodeFSMessage(msg)
	if err != nil {
		return filetransfer.FSMessage{}, err
	}
	if s.fsSendFn != nil {
		if err := s.fsSendFn(raw); err != nil {
			return filetransfer.FSMessage{}, err
		}
	} else {
		if err := s.channels.FS.Send(raw); err != nil {
			return filetransfer.FSMessage{}, err
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case resp := <-ch:
		if !resp.OK && resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-s.doneCh():
		return filetransfer.FSMessage{}, errors.New("remote session disconnected")
	case <-waitCtx.Done():
		return filetransfer.FSMessage{}, errors.New("remote filesystem request timed out")
	}
}

func (b *LiveBackend) FilesList(ctx context.Context, sessionID, path string) (map[string]any, error) {
	s, err := b.getSession(sessionID)
	if err != nil {
		return nil, err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{Type: filetransfer.FSMsgRoots})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"home_dir":     resp.HomeDir,
			"download_dir": resp.DownloadDir,
			"separator":    resp.Separator,
			"roots":        resp.Roots,
		}, nil
	}
	resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{Type: filetransfer.FSMsgList, Path: path})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"path":    resp.Path,
		"parent":  resp.Parent,
		"count":   len(resp.Entries),
		"entries": resp.Entries,
	}, nil
}

func (b *LiveBackend) FilesMkdir(ctx context.Context, sessionID, path string) error {
	s, err := b.getSession(sessionID)
	if err != nil {
		return err
	}
	if s.viewOnly {
		return errors.New("session is view-only; creating directories is disabled")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("path is required")
	}
	_, err = s.sendFSAndWait(ctx, filetransfer.FSMessage{Type: filetransfer.FSMsgMkdir, Path: path})
	return err
}

func (b *LiveBackend) FilesDownload(ctx context.Context, req FilesDownloadRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, false)
	if err != nil {
		return nil, err
	}
	remotePath := strings.TrimSpace(req.RemotePath)
	if remotePath == "" {
		return nil, errors.New("remote_path is required")
	}
	s.mu.Lock()
	if s.fileRx == nil {
		tmpDir, mErr := os.MkdirTemp("", "deskpeer-mcp-rx-*")
		if mErr != nil {
			s.mu.Unlock()
			return nil, mErr
		}
		rx, rErr := filetransfer.NewReceiver(tmpDir)
		if rErr != nil {
			_ = os.RemoveAll(tmpDir)
			s.mu.Unlock()
			return nil, rErr
		}
		s.fileRxDir = tmpDir
		s.fileRx = rx
	}
	transferID := "dl-" + protocol.NewID()[:12]
	doneCh := make(chan filetransfer.Event, 1)
	s.fileDoneCh[transferID] = doneCh
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.fileDoneCh, transferID)
		s.mu.Unlock()
	}()

	_, err = s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type:       filetransfer.FSMsgDownload,
		Paths:      []string{remotePath},
		TransferID: transferID,
	})
	if err != nil {
		return nil, err
	}
	dlCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	var ev filetransfer.Event
	select {
	case ev = <-doneCh:
	case <-s.doneCh():
		return nil, errors.New("remote session disconnected during file download")
	case <-dlCtx.Done():
		return nil, errors.New("file download timed out")
	}
	if ev.Type == "cancel" {
		return nil, errors.New("file download was canceled by remote host")
	}
	savedPath := ev.Path
	if dst := strings.TrimSpace(req.LocalPath); dst != "" {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		data, rErr := os.ReadFile(savedPath)
		if rErr != nil {
			return nil, rErr
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return nil, err
		}
		savedPath = dst
	}
	result := map[string]any{
		"ok":          true,
		"remote_path": remotePath,
		"local_path":  savedPath,
		"name":        ev.Manifest.Name,
		"size":        ev.Manifest.Size,
		"sha256":      ev.Manifest.SHA256,
	}
	if req.InlineMaxBytes > 0 {
		limit := min(req.InlineMaxBytes, 256*1024)
		data, rErr := os.ReadFile(savedPath)
		if rErr == nil {
			truncated := false
			if len(data) > limit {
				data = data[:limit]
				truncated = true
			}
			if utf8.Valid(data) {
				result["content"] = string(data)
				result["truncated"] = truncated
			} else {
				result["binary"] = true
			}
		}
	}
	return result, nil
}

func (b *LiveBackend) FilesUpload(ctx context.Context, req FilesUploadRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; uploading files is disabled")
	}
	if err := s.waitForChannelOpen(ctx, s.channels.Files, "files", 3*time.Second); err != nil {
		return nil, err
	}
	remoteDir := strings.TrimSpace(req.RemoteDir)
	if remoteDir == "" {
		return nil, errors.New("remote_dir is required")
	}

	srcPath := strings.TrimSpace(req.LocalPath)
	cleanupTmp := ""
	if srcPath == "" {
		name := filepath.Base(strings.TrimSpace(req.FileName))
		if name == "" || name == "." || name == "/" {
			return nil, errors.New("provide local_path or both content and file_name")
		}
		tmpDir, mErr := os.MkdirTemp("", "deskpeer-mcp-tx-*")
		if mErr != nil {
			return nil, mErr
		}
		cleanupTmp = tmpDir
		srcPath = filepath.Join(tmpDir, name)
		if wErr := os.WriteFile(srcPath, []byte(req.Content), 0o600); wErr != nil {
			_ = os.RemoveAll(tmpDir)
			return nil, wErr
		}
	}
	if cleanupTmp != "" {
		defer os.RemoveAll(cleanupTmp)
	}

	uploadCtx, uploadCancel := context.WithCancel(ctx)
	defer uploadCancel()
	go func() {
		select {
		case <-s.doneCh():
			uploadCancel()
		case <-uploadCtx.Done():
		}
	}()
	manifest, err := filetransfer.SendFileWithOptions(
		uploadCtx.Done(),
		srcPath,
		s.channels.Files.Send,
		s.channels.Files.BufferedAmount,
		nil,
		filetransfer.SendOptions{
			DestDir:    remoteDir,
			TransferID: "ul-" + protocol.NewID()[:12],
		},
	)
	if err != nil {
		return nil, fmt.Errorf("upload file: %w", err)
	}
	return map[string]any{
		"ok":         true,
		"name":       manifest.Name,
		"size":       manifest.Size,
		"sha256":     manifest.SHA256,
		"remote_dir": remoteDir,
	}, nil
}

func normalizeMCPAgentPermissionMode(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(trimmed) {
	case "auto_edit", "auto-edit":
		return agentcli.ModeApproveForMe
	case "plan", "read-only":
		return strings.ToLower(trimmed)
	}
	if canon := agentcli.CanonicalPermissionMode(trimmed); canon != "" {
		return canon
	}
	return trimmed
}

func (s *mcpSession) sendAgentMsg(ctx context.Context, msg protocol.AgentMessage) error {
	raw, err := protocol.MarshalAgentMessage(msg)
	if err != nil {
		return err
	}
	if s.agentSendFn != nil {
		s.agentSendMu.Lock()
		defer s.agentSendMu.Unlock()
		return s.agentSendFn(string(raw))
	}
	if err := s.waitForChannelOpen(ctx, s.channels.Agent, "agent", 3*time.Second); err != nil {
		return err
	}
	s.agentSendMu.Lock()
	defer s.agentSendMu.Unlock()
	return s.channels.Agent.SendText(string(raw))
}

func (s *mcpSession) fetchAgentTaskList(ctx context.Context) ([]protocol.AgentTaskSummary, error) {
	ch := make(chan agentTaskListWaitResult, 1)
	reqID := "tl-" + protocol.NewID()[:8]
	s.agentMu.Lock()
	s.agentTaskWaiter = append(s.agentTaskWaiter, ch)
	s.agentMu.Unlock()

	removeWaiter := func() {
		s.agentMu.Lock()
		keep := s.agentTaskWaiter[:0]
		for _, w := range s.agentTaskWaiter {
			if w != ch {
				keep = append(keep, w)
			}
		}
		s.agentTaskWaiter = keep
		s.agentMu.Unlock()
	}

	if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskList,
		RequestID: reqID,
	}); err != nil {
		removeWaiter()
		return nil, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	select {
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		return res.tasks, nil
	case <-s.doneCh():
		removeWaiter()
		return nil, errors.New("remote session disconnected while listing AI Agent tasks")
	case <-waitCtx.Done():
		removeWaiter()
		s.agentMu.Lock()
		var fallback []protocol.AgentTaskSummary
		if s.agentCatalog != nil {
			fallback = append([]protocol.AgentTaskSummary(nil), s.agentCatalog.ActiveTasks...)
		}
		s.agentMu.Unlock()
		return fallback, nil
	}
}

func matchRemoteTaskForMCP(tasks []protocol.AgentTaskSummary, agentID, convID, runID, taskID string, requireActive bool) (protocol.AgentTaskSummary, bool) {
	normAgent := strings.TrimSpace(agentID)
	normConv := strings.TrimSpace(convID)
	normRun := strings.TrimSpace(runID)
	normTask := strings.TrimSpace(taskID)

	var finishedMatch *protocol.AgentTaskSummary
	for i := range tasks {
		t := tasks[i]
		active := isMCPTaskActiveStatus(t.Status)
		if requireActive && !active {
			continue
		}
		matched := false
		switch {
		case normTask != "" && t.TaskID == normTask:
			matched = true
		case normRun != "" && (t.RunID == normRun || t.TaskID == normRun):
			matched = true
		case normConv != "" && (t.ConversationID == normConv || t.TaskID == normConv || t.RunID == normConv):
			if normAgent == "" || strings.EqualFold(t.AgentID, normAgent) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		if active {
			return t, true
		}
		if finishedMatch == nil {
			cp := t
			finishedMatch = &cp
		}
	}
	if !requireActive && finishedMatch != nil {
		return *finishedMatch, true
	}
	return protocol.AgentTaskSummary{}, false
}

func (b *LiveBackend) AgentList(ctx context.Context, sessionID string) (map[string]any, error) {
	s, err := b.getSession(sessionID)
	if err != nil {
		return nil, err
	}
	if s.kind != protocol.SessionKindAgent && !s.isDesktopLike() {
		return nil, fmt.Errorf("deskpeer_agent_list requires an 'agent', 'desktop', or 'omni' session (current kind: %s)", s.kind)
	}
	if s.agentSendFn == nil {
		if err := s.waitForChannelOpen(ctx, s.channels.Agent, "agent", 3*time.Second); err != nil {
			return nil, err
		}
	}
	ch := make(chan agentCatalogWaitResult, 1)
	reqID := "cat-" + protocol.NewID()[:8]
	s.agentMu.Lock()
	s.agentCatWaiter = append(s.agentCatWaiter, ch)
	s.agentMu.Unlock()

	removeWaiter := func() {
		s.agentMu.Lock()
		keep := s.agentCatWaiter[:0]
		for _, w := range s.agentCatWaiter {
			if w != ch {
				keep = append(keep, w)
			}
		}
		s.agentCatWaiter = keep
		s.agentMu.Unlock()
	}

	if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: reqID,
		Refresh:   true,
	}); err != nil {
		removeWaiter()
		return nil, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	select {
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		if res.catalog == nil {
			return nil, errors.New("empty AI Agent catalog returned by remote host")
		}
		return map[string]any{"catalog": *res.catalog}, nil
	case <-s.doneCh():
		removeWaiter()
		return nil, errors.New("remote session disconnected while waiting for AI Agent catalog")
	case <-waitCtx.Done():
		removeWaiter()
		return nil, errors.New("timed out waiting for remote AI Agent catalog")
	}
}

func (b *LiveBackend) AgentRun(ctx context.Context, req AgentRunRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindAgent, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; remote AI Agent execution is disabled")
	}
	if s.kind != protocol.SessionKindAgent && !s.isDesktopLike() {
		return nil, fmt.Errorf("deskpeer_agent_run requires an 'agent', 'desktop', or 'omni' session (current kind: %s)", s.kind)
	}
	agentID := strings.TrimSpace(req.AgentID)
	remoteConvID := strings.TrimSpace(req.RemoteSessionID)
	normMode := normalizeMCPAgentPermissionMode(req.PermissionMode)
	if s.shouldRouteAgentRunToCrew(req) {
		return b.agentRunCrew(ctx, s, req, normMode)
	}

	if req.Cancel {
		targetRunID := strings.TrimSpace(req.RunID)
		targetTaskID := strings.TrimSpace(req.TaskID)
		s.agentMu.Lock()
		if col := s.agentRunActive; col != nil {
			matches := (targetRunID == "" && targetTaskID == "" && remoteConvID == "") ||
				(targetRunID != "" && col.runID == targetRunID) ||
				(targetTaskID != "" && col.taskID == targetTaskID) ||
				(remoteConvID != "" && col.remoteSessionID == remoteConvID)
			if matches {
				if targetRunID == "" {
					targetRunID = col.runID
				}
				if targetTaskID == "" {
					targetTaskID = col.taskID
				}
			}
		}
		s.agentMu.Unlock()

		if targetRunID == "" && targetTaskID == "" && remoteConvID != "" {
			if tasks, lErr := s.fetchAgentTaskList(ctx); lErr == nil {
				if matched, ok := matchRemoteTaskForMCP(tasks, agentID, remoteConvID, "", "", true); ok {
					targetTaskID = matched.TaskID
					targetRunID = matched.RunID
				}
			}
		}
		if targetTaskID != "" {
			_ = s.sendAgentMsg(ctx, protocol.AgentMessage{
				Type:   protocol.AgentMsgTaskCancel,
				TaskID: targetTaskID,
			})
		}
		if targetRunID != "" || targetTaskID == "" {
			if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
				Type:  protocol.AgentMsgCancel,
				RunID: targetRunID,
			}); err != nil && targetTaskID == "" {
				return nil, err
			}
		}
		resp := map[string]any{
			"ok":        true,
			"cancelled": true,
		}
		if targetRunID != "" {
			resp["run_id"] = targetRunID
		}
		if targetTaskID != "" {
			resp["task_id"] = targetTaskID
		}
		if remoteConvID != "" {
			resp["remote_session_id"] = remoteConvID
		}
		return resp, nil
	}

	targetTaskID := strings.TrimSpace(req.TaskID)
	prompt := strings.TrimSpace(req.Prompt)

	// Poll / collect buffered replay output for an existing background task_id when prompt is omitted.
	if targetTaskID != "" && prompt == "" {
		return b.pollAgentTaskByID(ctx, s, targetTaskID, agentID, remoteConvID, normMode, req.TimeoutSec)
	}

	if agentID == "" || prompt == "" {
		return nil, errors.New("agent_id and prompt are required")
	}

	runID := "run-" + protocol.NewID()[:12]
	taskID := targetTaskID
	if taskID == "" {
		taskID = runID
	}
	reqID := "req-" + protocol.NewID()[:8]
	col := &agentRunCollector{
		reqID:           reqID,
		runID:           runID,
		taskID:          taskID,
		agentID:         agentID,
		mode:            normMode,
		remoteSessionID: remoteConvID,
		allowReattach:   remoteConvID != "",
		reattachCh:      make(chan struct{}, 1),
		startedCh:       make(chan struct{}, 1),
		initCh:          make(chan struct{}, 1),
		doneCh:          make(chan agentRunOutcome, 1),
	}
	s.agentMu.Lock()
	if s.agentRunActive != nil {
		s.agentMu.Unlock()
		return nil, errors.New("another remote AI Agent run is already in progress on this session")
	}
	s.agentRunActive = col
	s.agentMu.Unlock()

	sendErr := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:           protocol.AgentMsgRun,
		RequestID:      reqID,
		RunID:          runID,
		TaskID:         taskID,
		AgentID:        agentID,
		Cwd:            strings.TrimSpace(req.Cwd),
		Prompt:         prompt,
		Model:          strings.TrimSpace(req.Model),
		Mode:           normMode,
		ConversationID: remoteConvID,
		UseWorktree:    req.UseWorktree,
	})
	if sendErr != nil {
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		s.agentMu.Unlock()
		return nil, sendErr
	}

	if req.Background {
		return b.awaitBackgroundTaskLaunch(ctx, s, col, agentID, runID, taskID)
	}

	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 180 * time.Second
	} else if timeout > 600*time.Second {
		timeout = 600 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		select {
		case <-col.reattachCh:
			tasks, lErr := s.fetchAgentTaskList(runCtx)
			matched, ok := protocol.AgentTaskSummary{}, false
			if lErr == nil {
				matched, ok = matchRemoteTaskForMCP(tasks, agentID, remoteConvID, "", "", false)
			}
			if !ok {
				s.agentMu.Lock()
				if s.agentRunActive == col {
					s.agentRunActive = nil
				}
				s.agentMu.Unlock()
				return nil, errors.New("this conversation already has an active run in progress on the host")
			}
			s.agentMu.Lock()
			col.taskID = matched.TaskID
			col.runID = firstNonEmpty(matched.RunID, matched.TaskID)
			col.reattached = true
			if matched.ConversationID != "" {
				col.remoteSessionID = matched.ConversationID
			}
			s.agentMu.Unlock()

			subErr := s.sendAgentMsg(runCtx, protocol.AgentMessage{
				Type:      protocol.AgentMsgTaskSubscribe,
				RequestID: "ts-" + protocol.NewID()[:8],
				TaskID:    matched.TaskID,
				SinceSeq:  0,
			})
			if subErr != nil {
				s.agentMu.Lock()
				if s.agentRunActive == col {
					s.agentRunActive = nil
				}
				s.agentMu.Unlock()
				return nil, subErr
			}

		case out := <-col.doneCh:
			if out.errMsg != "" {
				return nil, errors.New(out.errMsg)
			}
			resp := map[string]any{
				"ok":                true,
				"run_id":            firstNonEmpty(out.runID, runID),
				"agent_id":          agentID,
				"remote_session_id": out.remoteSessionID,
				"exit_code":         out.exitCode,
				"output":            out.text,
				"thinking":          truncateText(out.thinking, 2000),
				"tools":             out.tools,
			}
			if out.taskID != "" {
				resp["task_id"] = out.taskID
			}
			if out.reattached {
				resp["reattached"] = true
			}
			return resp, nil

		case <-s.doneCh():
			s.agentMu.Lock()
			if s.agentRunActive == col {
				s.agentRunActive = nil
			}
			s.agentMu.Unlock()
			return nil, errors.New("remote session disconnected during AI Agent execution")

		case <-runCtx.Done():
			s.agentMu.Lock()
			activeRunID := firstNonEmpty(col.runID, runID)
			activeTaskID := col.taskID
			reattached := col.reattached
			if s.agentRunActive == col {
				s.agentRunActive = nil
			}
			partial := col.text.String()
			thinking := truncateText(col.thinking.String(), 2000)
			tools := append([]map[string]any(nil), col.tools...)
			statusMsg := col.statusMsg
			remoteSessID := col.remoteSessionID
			s.agentMu.Unlock()

			if !reattached {
				_ = s.sendAgentMsg(context.Background(), protocol.AgentMessage{Type: protocol.AgentMsgCancel, RunID: activeRunID})
			}
			resp := map[string]any{
				"ok":             false,
				"timed_out":      true,
				"run_id":         activeRunID,
				"partial_output": partial,
			}
			if activeTaskID != "" {
				resp["task_id"] = activeTaskID
			}
			if reattached {
				resp["reattached"] = true
			}
			if remoteSessID != "" {
				resp["remote_session_id"] = remoteSessID
			}
			if statusMsg != "" {
				resp["status"] = statusMsg
			}
			if thinking != "" {
				resp["thinking"] = thinking
			}
			if len(tools) > 0 {
				resp["tools"] = tools
			}
			return resp, nil
		}
	}
}

func (b *LiveBackend) awaitBackgroundTaskLaunch(
	ctx context.Context,
	s *mcpSession,
	col *agentRunCollector,
	agentID, runID, taskID string,
) (map[string]any, error) {
	detachAndSnapshot := func() map[string]any {
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		remoteSessID := col.remoteSessionID
		statusMsg := col.statusMsg
		partial := col.text.String()
		s.agentMu.Unlock()

		resp := map[string]any{
			"ok":         true,
			"background": true,
			"status":     protocol.AgentTaskStatusRunning,
			"task_id":    taskID,
			"run_id":     runID,
			"agent_id":   agentID,
		}
		if remoteSessID != "" {
			resp["remote_session_id"] = remoteSessID
		}
		if statusMsg != "" {
			resp["status_message"] = statusMsg
		}
		if partial != "" {
			resp["partial_output"] = partial
		}
		return resp
	}

	finishFromOutcome := func(out agentRunOutcome) (map[string]any, error) {
		if out.errMsg != "" {
			return nil, errors.New(out.errMsg)
		}
		resp := map[string]any{
			"ok":                true,
			"background":        true,
			"status":            protocol.AgentTaskStatusDone,
			"task_id":           firstNonEmpty(out.taskID, taskID),
			"run_id":            firstNonEmpty(out.runID, runID),
			"agent_id":          agentID,
			"remote_session_id": out.remoteSessionID,
			"exit_code":         out.exitCode,
			"output":            out.text,
			"thinking":          truncateText(out.thinking, 2000),
			"tools":             out.tools,
		}
		return resp, nil
	}

	startupTimer := time.NewTimer(1500 * time.Millisecond)
	defer startupTimer.Stop()

	select {
	case out := <-col.doneCh:
		return finishFromOutcome(out)
	case <-col.initCh:
		return detachAndSnapshot(), nil
	case <-col.startedCh:
		// Wait briefly in case session_init with conversation_id arrives right after first status event.
		initGrace := time.NewTimer(200 * time.Millisecond)
		defer initGrace.Stop()
		select {
		case out := <-col.doneCh:
			return finishFromOutcome(out)
		case <-col.initCh:
			return detachAndSnapshot(), nil
		case <-initGrace.C:
			return detachAndSnapshot(), nil
		case <-ctx.Done():
			return detachAndSnapshot(), nil
		}
	case <-startupTimer.C:
		return detachAndSnapshot(), nil
	case <-s.doneCh():
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		s.agentMu.Unlock()
		return nil, errors.New("remote session disconnected while launching background AI Agent task")
	case <-ctx.Done():
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		s.agentMu.Unlock()
		return nil, ctx.Err()
	}
}

func (b *LiveBackend) pollAgentTaskByID(
	ctx context.Context,
	s *mcpSession,
	targetTaskID, agentID, remoteConvID, normMode string,
	timeoutSec int,
) (map[string]any, error) {
	var initialSummary *protocol.AgentTaskSummary
	if tasks, lErr := s.fetchAgentTaskList(ctx); lErr == nil && len(tasks) > 0 {
		if matched, ok := matchRemoteTaskForMCP(tasks, agentID, "", targetTaskID, targetTaskID, false); ok {
			cp := matched
			initialSummary = &cp
			targetTaskID = matched.TaskID
			if agentID == "" {
				agentID = matched.AgentID
			}
			if remoteConvID == "" {
				remoteConvID = matched.ConversationID
			}
		}
	}

	subReqID := "ts-" + protocol.NewID()[:8]
	col := &agentRunCollector{
		reqID:           subReqID,
		taskID:          targetTaskID,
		agentID:         agentID,
		mode:            normMode,
		remoteSessionID: remoteConvID,
		reattached:      true,
		replayReadyCh:   make(chan struct{}, 1),
		doneCh:          make(chan agentRunOutcome, 1),
	}
	if initialSummary != nil {
		col.runID = firstNonEmpty(initialSummary.RunID, initialSummary.TaskID)
		col.taskStatus = initialSummary.Status
		col.taskError = initialSummary.Error
	}

	s.agentMu.Lock()
	if s.agentRunActive != nil {
		s.agentMu.Unlock()
		return nil, errors.New("another remote AI Agent run or subscription is already active on this session")
	}
	s.agentRunActive = col
	s.agentMu.Unlock()

	if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:      protocol.AgentMsgTaskSubscribe,
		RequestID: subReqID,
		TaskID:    targetTaskID,
		SinceSeq:  0,
	}); err != nil {
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		s.agentMu.Unlock()
		return nil, err
	}

	formatOutcome := func(out agentRunOutcome) (map[string]any, error) {
		if out.errorCode == "task_not_found" {
			return nil, errors.New(out.errMsg)
		}
		status := firstNonEmpty(out.taskStatus, protocol.AgentTaskStatusDone)
		if out.errMsg != "" {
			if status == "" || isMCPTaskActiveStatus(status) || status == protocol.AgentTaskStatusDone {
				status = protocol.AgentTaskStatusError
			}
			resp := map[string]any{
				"ok":                false,
				"status":            status,
				"error":             out.errMsg,
				"task_id":           firstNonEmpty(out.taskID, targetTaskID),
				"run_id":            firstNonEmpty(out.runID, targetTaskID),
				"remote_session_id": out.remoteSessionID,
				"exit_code":         out.exitCode,
				"output":            out.text,
				"thinking":          truncateText(out.thinking, 2000),
				"tools":             out.tools,
			}
			if agentID != "" {
				resp["agent_id"] = agentID
			}
			return resp, nil
		}
		resp := map[string]any{
			"ok":                true,
			"status":            protocol.AgentTaskStatusDone,
			"task_id":           firstNonEmpty(out.taskID, targetTaskID),
			"run_id":            firstNonEmpty(out.runID, targetTaskID),
			"remote_session_id": out.remoteSessionID,
			"exit_code":         out.exitCode,
			"output":            out.text,
			"thinking":          truncateText(out.thinking, 2000),
			"tools":             out.tools,
		}
		if agentID != "" {
			resp["agent_id"] = agentID
		}
		return resp, nil
	}

	snapshotActive := func(timedOut bool) map[string]any {
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		status := firstNonEmpty(col.taskStatus, protocol.AgentTaskStatusRunning)
		effRunID := firstNonEmpty(col.runID, targetTaskID)
		effAgent := firstNonEmpty(col.agentID, agentID)
		remoteSessID := col.remoteSessionID
		partial := col.text.String()
		thinking := truncateText(col.thinking.String(), 2000)
		tools := append([]map[string]any(nil), col.tools...)
		statusMsg := col.statusMsg
		lastSeq := col.lastSeq
		s.agentMu.Unlock()

		resp := map[string]any{
			"ok":             true,
			"background":     true,
			"status":         status,
			"task_id":        targetTaskID,
			"run_id":         effRunID,
			"output":         partial,
			"partial_output": partial,
			"last_seq":       lastSeq,
		}
		if timedOut {
			resp["timed_out"] = true
		}
		if effAgent != "" {
			resp["agent_id"] = effAgent
		}
		if remoteSessID != "" {
			resp["remote_session_id"] = remoteSessID
		}
		if statusMsg != "" {
			resp["status_message"] = statusMsg
		}
		if thinking != "" {
			resp["thinking"] = thinking
		}
		if len(tools) > 0 {
			resp["tools"] = tools
		}
		return resp
	}

	// Instant status + buffered replay poll when timeout_sec <= 0.
	if timeoutSec <= 0 {
		pollTimer := time.NewTimer(4 * time.Second)
		defer pollTimer.Stop()
		select {
		case out := <-col.doneCh:
			return formatOutcome(out)
		case <-col.replayReadyCh:
			// Check non-blocking doneCh once in case terminal TurnDone triggered both.
			select {
			case out := <-col.doneCh:
				return formatOutcome(out)
			default:
			}
			return snapshotActive(false), nil
		case <-s.doneCh():
			s.agentMu.Lock()
			if s.agentRunActive == col {
				s.agentRunActive = nil
			}
			s.agentMu.Unlock()
			return nil, errors.New("remote session disconnected while polling AI Agent task")
		case <-pollTimer.C:
			return snapshotActive(false), nil
		case <-ctx.Done():
			s.agentMu.Lock()
			if s.agentRunActive == col {
				s.agentRunActive = nil
			}
			s.agentMu.Unlock()
			return nil, ctx.Err()
		}
	}

	waitDur := time.Duration(timeoutSec) * time.Second
	if waitDur > 600*time.Second {
		waitDur = 600 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, waitDur)
	defer cancel()

	select {
	case out := <-col.doneCh:
		return formatOutcome(out)
	case <-s.doneCh():
		s.agentMu.Lock()
		if s.agentRunActive == col {
			s.agentRunActive = nil
		}
		s.agentMu.Unlock()
		return nil, errors.New("remote session disconnected while waiting for AI Agent task")
	case <-waitCtx.Done():
		return snapshotActive(true), nil
	}
}

func normalizeButton(btn string) string {
	switch strings.ToLower(strings.TrimSpace(btn)) {
	case "right", "secondary":
		return "right"
	case "middle", "wheel":
		return "middle"
	default:
		return "left"
	}
}

func normalizeKeyList(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if n := normalizeKeyName(k); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func normalizeKeyName(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	switch k {
	case "control", "ctrl", "lctrl", "rctrl":
		return "ctrl"
	case "shift", "lshift", "rshift":
		return "shift"
	case "alt", "option", "opt", "lalt", "ralt":
		return "alt"
	case "meta", "win", "windows", "super", "cmd", "command", "gui":
		return "meta"
	case "return", "enter":
		return "enter"
	case "esc", "escape":
		return "escape"
	case "spacebar", "space", " ":
		return "space"
	case "bs", "backspace":
		return "backspace"
	case "del", "delete":
		return "delete"
	case "ins", "insert":
		return "insert"
	case "pgup", "pageup", "page_up":
		return "pageup"
	case "pgdn", "pagedown", "page_down":
		return "pagedown"
	case "arrowup", "up":
		return "up"
	case "arrowdown", "down":
		return "down"
	case "arrowleft", "left":
		return "left"
	case "arrowright", "right":
		return "right"
	default:
		return k
	}
}

func parseKeyCombo(combo, key string, modifiers []string) (string, []string, error) {
	if strings.TrimSpace(combo) != "" {
		parts := strings.Split(combo, "+")
		var mods []string
		var mainKey string
		for i, p := range parts {
			n := normalizeKeyName(p)
			if n == "" {
				continue
			}
			if i < len(parts)-1 && (n == "ctrl" || n == "shift" || n == "alt" || n == "meta") {
				mods = append(mods, n)
			} else {
				mainKey = n
			}
		}
		if mainKey == "" {
			return "", nil, fmt.Errorf("invalid key combo %q", combo)
		}
		return mainKey, mods, nil
	}
	mainKey := normalizeKeyName(key)
	if mainKey == "" {
		return "", nil, errors.New("key or combo is required")
	}
	return mainKey, normalizeKeyList(modifiers), nil
}

var keyNameToHID = map[string]uint32{
	"enter": 0x28, "escape": 0x29, "backspace": 0x2a, "tab": 0x2b, "space": 0x2c,
	"-": 0x2d, "=": 0x2e, "[": 0x2f, "]": 0x30, "\\": 0x31, ";": 0x33, "'": 0x34, "`": 0x35,
	",": 0x36, ".": 0x37, "/": 0x38,
	"f1": 0x3a, "f2": 0x3b, "f3": 0x3c, "f4": 0x3d, "f5": 0x3e, "f6": 0x3f,
	"f7": 0x40, "f8": 0x41, "f9": 0x42, "f10": 0x43, "f11": 0x44, "f12": 0x45,
	"insert": 0x49, "home": 0x4a, "pageup": 0x4b, "delete": 0x4c, "end": 0x4d, "pagedown": 0x4e,
	"right": 0x4f, "left": 0x50, "down": 0x51, "up": 0x52,
	"ctrl": 0xe0, "shift": 0xe1, "alt": 0xe2, "meta": 0xe3,
}

func keyEvent(action, key string) input.Event {
	key = normalizeKeyName(key)
	var hid uint32
	if code, ok := keyNameToHID[key]; ok {
		hid = code
	} else if len([]rune(key)) == 1 {
		r := []rune(key)[0]
		if r >= 'a' && r <= 'z' {
			hid = 0x04 + uint32(r-'a')
		} else if r >= '1' && r <= '9' {
			hid = 0x1e + uint32(r-'1')
		} else if r == '0' {
			hid = 0x27
		}
	}
	return input.Event{Type: "key", Action: action, Key: key, Code: hid}
}
