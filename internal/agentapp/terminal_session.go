package agentapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	termMaxOpQueue = 64
	termReadChunk  = 16 * 1024
)

type termOpKind int

const (
	termOpOpen termOpKind = iota + 1
	termOpResize
	termOpClose
	termOpShells
	termOpSetDefault
	termOpInput
)

type termOp struct {
	kind         termOpKind
	seq          uint64
	msg          protocol.TerminalMessage
	pendingInput []byte
}

func (s *liveSession) terminalAllowed() bool {
	if s == nil || s.agentOnly || s.filesOnly || s.portForwardOnly || envFlag("DESKPEER_DISABLE_TERMINAL") {
		return false
	}
	if !s.currentPermissions().Terminal {
		return false
	}
	return s.shellOnly || s.headless || s.canManageShells() || envFlag("DESKPEER_ALLOW_TERMINAL")
}

func (s *liveSession) canManageShells() bool {
	return s != nil && s.trusted && !s.isExternalGuest()
}

func (s *liveSession) hostDefaultShell() string {
	if s == nil || s.agent == nil {
		return ""
	}
	policyPath := s.agent.resolvedHostPolicyPath()
	if policyPath == "" {
		return ""
	}
	policy, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(policy.DefaultShell))
}

func (s *liveSession) discoverShells(defaultShell string) []protocol.ShellProfile {
	if s != nil && s.agent != nil && s.agent.shellDiscoverFn != nil {
		return s.agent.shellDiscoverFn(defaultShell)
	}
	return terminal.DiscoverShells(defaultShell)
}

func (s *liveSession) resolveShellForOpen(wantShellID, defaultShell string) (protocol.ShellProfile, []string, []protocol.ShellProfile, error) {
	profiles := s.discoverShells(defaultShell)
	want := strings.TrimSpace(wantShellID)
	if want == "" && strings.TrimSpace(defaultShell) == "" && (s == nil || s.agent == nil || s.agent.shellDiscoverFn == nil) {
		if envShell := strings.TrimSpace(os.Getenv("DESKPEER_SHELL")); envShell != "" {
			cleanedEnv := filepath.Clean(envShell)
			for _, p := range profiles {
				if strings.EqualFold(p.ID, envShell) || (p.Path != "" && filepath.Clean(p.Path) == cleanedEnv) {
					return p, terminal.ShellLaunchArgs(p.ID), profiles, nil
				}
			}
		}
	}
	profile, args, err := terminal.ResolveShellLaunchFromProfiles(profiles, want, defaultShell)
	if err != nil {
		return protocol.ShellProfile{}, nil, profiles, err
	}
	return profile, args, profiles, nil
}

func (s *liveSession) sendTerminalMode() {
	if !s.terminalAllowed() {
		return
	}
	control := s.controlChannel()
	if control == nil {
		return
	}
	defaultShell := s.hostDefaultShell()
	shellLabel := ""
	if profile, _, _, err := s.resolveShellForOpen("", defaultShell); err == nil && profile.Path != "" {
		shellLabel = profile.Path
	} else if !winlock.IsRunningAsSystem() {
		shellLabel = terminal.ResolveShell("")
	}
	enabled := true
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:    protocol.ControlTerminalMode,
		Enabled: &enabled,
		Message: shellLabel,
	})
	s.pushInitialTerminalShells()
}

func (s *liveSession) pushInitialTerminalShells() {
	if s == nil || (!s.shellOnly && !s.headless) || !s.terminalAllowed() {
		return
	}
	dc := s.terminalChannel()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return
	}
	if s.termShellsPushed.CompareAndSwap(false, true) {
		_ = s.enqueueTerminalOp(termOp{kind: termOpShells})
	}
}

func (s *liveSession) sendTerminalShells(requestID string) {
	if !s.terminalAllowed() {
		return
	}
	defaultShell := s.hostDefaultShell()
	profiles := s.discoverShells(defaultShell)
	s.sendTerminalMsg(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgShells,
		RequestID:       strings.TrimSpace(requestID),
		DefaultShell:    defaultShell,
		Shells:          profiles,
		CanManageShells: s.canManageShells(),
	})
}

func (s *liveSession) terminalChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.Terminal
}

func (s *liveSession) sendTerminalMsg(msg protocol.TerminalMessage) error {
	dc := s.terminalChannel()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("terminal channel is not open")
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(raw) > protocol.TerminalMaxMessageBytes {
		return errors.New("terminal message exceeds frame size limit")
	}
	s.termSendMu.Lock()
	defer s.termSendMu.Unlock()
	if !waitAgentBackpressure(
		s.sessionContext(),
		func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
		dc.BufferedAmount,
		s.done,
		s.sessionContext().Done(),
		agentBackpressureTimeout,
	) {
		return errors.New("terminal channel backpressure or closed")
	}
	return dc.SendText(string(raw))
}

func (s *liveSession) attachTerminalChannel(dc *webrtc.DataChannel) {
	s.channelsMu.Lock()
	s.channels.Terminal = dc
	s.channelsMu.Unlock()

	dc.OnOpen(func() {
		s.pushInitialTerminalShells()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		s.handleTerminalMessage(msg.Data)
	})
	dc.OnClose(func() {
		go s.stopTerminal()
	})
	if dc.ReadyState() == webrtc.DataChannelStateOpen {
		s.pushInitialTerminalShells()
	}
}

func (s *liveSession) enqueueTerminalOp(op termOp) bool {
	s.terminalMu.Lock()
	defer s.terminalMu.Unlock()
	if s.termClosed || (s.ctx != nil && s.ctx.Err() != nil) {
		return true
	}
	coalesceResize := op.kind == termOpResize && len(s.termOps) > 0 && s.termOps[len(s.termOps)-1].kind == termOpResize
	if !coalesceResize && len(s.termOps) >= termMaxOpQueue {
		return false
	}
	s.termOpSeq++
	op.seq = s.termOpSeq
	if op.kind == termOpOpen || op.kind == termOpClose {
		s.termOpenCutoffSeq = op.seq
		s.termLifecycleStarted = true
	}
	if coalesceResize {
		s.termOps[len(s.termOps)-1] = op
	} else {
		s.termOps = append(s.termOps, op)
	}
	if !s.termOpRunning {
		s.termOpRunning = true
		go s.runTerminalWorker()
	}
	return true
}

func (s *liveSession) runTerminalWorker() {
	for {
		s.terminalMu.Lock()
		if s.termClosed || (s.ctx != nil && s.ctx.Err() != nil) || len(s.termOps) == 0 {
			if s.termClosed {
				s.termOps = nil
			}
			s.termOpRunning = false
			s.terminalMu.Unlock()
			return
		}
		op := s.termOps[0]
		s.termOps = s.termOps[1:]
		s.terminalMu.Unlock()

		switch op.kind {
		case termOpOpen:
			s.execTerminalOpen(op)
		case termOpResize:
			s.execTerminalResize(op.msg)
		case termOpClose:
			s.execTerminalClose(op.msg)
		case termOpShells:
			s.sendTerminalShells(op.msg.RequestID)
		case termOpSetDefault:
			s.execTerminalSetDefault(op.msg)
		case termOpInput:
			if !s.terminalAllowed() {
				continue
			}
			reqID := strings.TrimSpace(op.msg.RequestID)
			s.terminalMu.Lock()
			writer := s.termWriter
			matchesReq := reqID == "" || s.termReqID == "" || reqID == s.termReqID
			s.terminalMu.Unlock()
			if writer != nil && matchesReq && len(op.pendingInput) > 0 {
				if err := writer.enqueue(op.pendingInput); errors.Is(err, errAgentPTYBackpressure) {
					_ = s.sendTerminalMsg(protocol.TerminalMessage{
						Type:      protocol.TerminalMsgError,
						RequestID: reqID,
						ErrorCode: "pty_input_backpressure",
						Error:     err.Error(),
					})
				}
			}
		}
	}
}

func (s *liveSession) execTerminalOpen(op termOp) {
	msg := op.msg
	pendingInput := op.pendingInput
	if s == nil || (s.ctx != nil && s.ctx.Err() != nil) {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.terminalAllowed() {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: "terminal_disabled",
			Error:     "remote terminal is not enabled on this host",
		})
		return
	}
	s.terminalMu.Lock()
	superseded := s.termClosed || op.seq < s.termOpenCutoffSeq
	s.terminalMu.Unlock()
	if superseded {
		return
	}
	wantShellID := strings.TrimSpace(msg.ShellID)
	cols, rows := protocol.ClampTerminalSize(msg.Cols, msg.Rows)
	defaultShell := s.hostDefaultShell()

	profile, args, profiles, err := s.resolveShellForOpen(wantShellID, defaultShell)
	if err != nil {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ShellID:   wantShellID,
			ErrorCode: terminalErrorCode(err),
			Error:     err.Error(),
		})
		return
	}

	s.terminalMu.Lock()
	if s.termClosed || (s.ctx != nil && s.ctx.Err() != nil) || op.seq < s.termOpenCutoffSeq {
		s.terminalMu.Unlock()
		return
	}
	// Legacy idempotent re-open (no explicit request_id or shell_id) keeps the
	// already-running shell alive and simply resizes + re-emits ready.
	if reqID == "" && wantShellID == "" && s.termSess != nil {
		existing := s.termSess
		existingWriter := s.termWriter
		existingShellID := s.termShellID
		s.terminalMu.Unlock()
		_ = existing.Resize(cols, rows)
		if len(pendingInput) > 0 && existingWriter != nil {
			_ = existingWriter.enqueue(pendingInput)
		}
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:            protocol.TerminalMsgReady,
			RequestID:       reqID,
			ShellID:         existingShellID,
			Shell:           existing.Shell(),
			DefaultShell:    defaultShell,
			Shells:          profiles,
			CanManageShells: s.canManageShells(),
			Cols:            cols,
			Rows:            rows,
		})
		return
	}

	s.termGen++
	gen := s.termGen
	oldSess := s.termSess
	oldWriter := s.termWriter
	s.termSess = nil
	s.termWriter = nil
	s.termReqID = ""
	s.termShellID = ""
	s.terminalMu.Unlock()

	if oldWriter != nil {
		oldWriter.close()
	}
	if oldSess != nil {
		_ = oldSess.Close()
	}

	targetCwd := ""
	if !s.isExternalGuest() {
		cand := strings.TrimSpace(msg.Cwd)
		if cand == "" {
			cand = strings.TrimSpace(s.initialCwd)
		}
		if cand != "" {
			if realDir, dErr := validateEscalationDir(cand); dErr == nil {
				targetCwd = realDir
			}
		}
	}

	var sess *terminal.Session
	if s.agent != nil && s.agent.terminalStartFn != nil {
		sess, err = s.agent.terminalStartFn(cols, rows, profile.Path, args)
	} else {
		sess, err = startLocalTerminalSessionInDir(cols, rows, profile.Path, args, targetCwd)
	}
	if err != nil {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ShellID:   profile.ID,
			ErrorCode: terminalErrorCode(err),
			Error:     err.Error(),
		})
		return
	}

	s.terminalMu.Lock()
	if s.termClosed || (s.ctx != nil && s.ctx.Err() != nil) || s.termGen != gen || op.seq < s.termOpenCutoffSeq || !s.terminalAllowed() {
		s.terminalMu.Unlock()
		_ = sess.Close()
		return
	}
	writer := newAgentPtyWriter(sess)
	s.termSess = sess
	s.termWriter = writer
	s.termReqID = reqID
	s.termShellID = profile.ID
	s.terminalMu.Unlock()

	if len(pendingInput) > 0 {
		_ = writer.enqueue(pendingInput)
	}
	if profile.Name != "" {
		s.addHostAudit("shell", fmt.Sprintf("已启动远程 Shell 终端（%s）", profile.Name))
	} else {
		s.addHostAudit("shell", fmt.Sprintf("已启动远程 Shell 终端（%s）", profile.ID))
	}
	s.publishHostPresence()

	_ = s.sendTerminalMsg(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgReady,
		RequestID:       reqID,
		ShellID:         profile.ID,
		Shell:           profile.Path,
		Cwd:             targetCwd,
		DefaultShell:    defaultShell,
		Shells:          profiles,
		CanManageShells: s.canManageShells(),
		Cols:            cols,
		Rows:            rows,
	})
	go s.streamTerminalOutput(sess, writer, gen, reqID, profile.ID)
}

func (s *liveSession) execTerminalResize(msg protocol.TerminalMessage) {
	cols, rows := protocol.ClampTerminalSize(msg.Cols, msg.Rows)
	reqID := strings.TrimSpace(msg.RequestID)
	s.terminalMu.Lock()
	if s.termClosed || s.termSess == nil || (reqID != "" && s.termReqID != "" && reqID != s.termReqID) {
		s.terminalMu.Unlock()
		return
	}
	sess := s.termSess
	s.terminalMu.Unlock()
	_ = sess.Resize(cols, rows)
}

func (s *liveSession) execTerminalClose(msg protocol.TerminalMessage) {
	reqID := strings.TrimSpace(msg.RequestID)
	s.terminalMu.Lock()
	if reqID != "" && s.termReqID != "" && reqID != s.termReqID {
		s.terminalMu.Unlock()
		return
	}
	s.termGen++
	sess := s.termSess
	writer := s.termWriter
	s.termSess = nil
	s.termWriter = nil
	s.termReqID = ""
	s.termShellID = ""
	s.terminalMu.Unlock()
	if writer != nil {
		writer.close()
	}
	if sess != nil {
		_ = sess.Close()
	}
}

func (s *liveSession) execTerminalSetDefault(msg protocol.TerminalMessage) {
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.terminalAllowed() {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: "terminal_disabled",
			Error:     "remote terminal is not enabled on this host",
		})
		return
	}
	if !s.canManageShells() {
		s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: "forbidden",
			Error:     "only the host account owner can change the default shell",
		})
		return
	}
	shellID := strings.ToLower(strings.TrimSpace(msg.ShellID))
	if shellID != "" {
		profiles := s.discoverShells("")
		matched, _, err := terminal.ResolveShellLaunchFromProfiles(profiles, shellID, "")
		if err != nil {
			s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: reqID,
				ShellID:   shellID,
				ErrorCode: "shell_not_found",
				Error:     terminal.ErrShellNotFound.Error(),
			})
			return
		}
		shellID = strings.ToLower(strings.TrimSpace(matched.ID))
	}
	if s.agent == nil {
		s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: "policy_error",
			Error:     "host policy path is unavailable",
		})
		return
	}
	s.agent.hostPolicyMu.Lock()
	policyPath := s.agent.resolvedHostPolicyPath()
	if policyPath == "" {
		s.agent.hostPolicyMu.Unlock()
		s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: "policy_error",
			Error:     "host policy path is unavailable",
		})
		return
	}
	policy, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		s.agent.hostPolicyMu.Unlock()
		s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: terminalErrorCode(err),
			Error:     err.Error(),
		})
		return
	}
	policy.DefaultShell = shellID
	if err := hostsession.SavePolicy(policyPath, policy); err != nil {
		s.agent.hostPolicyMu.Unlock()
		s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: reqID,
			ErrorCode: terminalErrorCode(err),
			Error:     err.Error(),
		})
		return
	}
	s.agent.hostPolicyMu.Unlock()

	label := shellID
	if label == "" {
		label = "auto"
	}
	s.addHostAudit("shell", fmt.Sprintf("已更新默认远程 Shell：%s", label))
	s.publishHostPresence()

	s.sendTerminalMsg(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgShells,
		RequestID:       reqID,
		DefaultShell:    shellID,
		Shells:          s.discoverShells(shellID),
		CanManageShells: true,
	})
}

func (s *liveSession) streamTerminalOutput(sess *terminal.Session, writer *agentPtyWriter, gen uint64, reqID, shellID string) {
	isCurrent := func() bool {
		s.terminalMu.Lock()
		active := !s.termClosed && s.termSess == sess && s.termGen == gen
		s.terminalMu.Unlock()
		return active
	}
	buf := make([]byte, termReadChunk)
	for {
		n, err := sess.Read(buf)
		if n > 0 {
			if !isCurrent() || !s.terminalAllowed() {
				break
			}
			if sendErr := s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgOutput,
				RequestID: reqID,
				ShellID:   shellID,
				Data:      protocol.EncodeTerminalData(buf[:n]),
			}); sendErr != nil {
				break
			}
		}
		if err != nil {
			if err != io.EOF && s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("terminal read stopped", "shell_id", shellID, "err", err)
			}
			break
		}
	}
	code, _ := sess.Wait()
	if writer != nil {
		writer.close()
	}
	s.terminalMu.Lock()
	stillActive := !s.termClosed && s.termSess == sess && s.termGen == gen
	if stillActive {
		s.termSess = nil
		s.termWriter = nil
		s.termReqID = ""
		s.termShellID = ""
	}
	s.terminalMu.Unlock()
	_ = sess.Close()
	if stillActive {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgExit,
			RequestID: reqID,
			ShellID:   shellID,
			Code:      code,
		})
	}
}

func (s *liveSession) handleTerminalMessage(raw []byte) {
	if len(raw) > protocol.TerminalMaxMessageBytes {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			ErrorCode: "invalid_message",
			Error:     "terminal message exceeds maximum size",
		})
		return
	}
	var msg protocol.TerminalMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	if err := protocol.ValidateTerminalMessage(msg); err != nil {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: strings.TrimSpace(msg.RequestID),
			ErrorCode: "invalid_message",
			Error:     err.Error(),
		})
		return
	}
	if !s.terminalAllowed() {
		_ = s.sendTerminalMsg(protocol.TerminalMessage{
			Type:      protocol.TerminalMsgError,
			RequestID: strings.TrimSpace(msg.RequestID),
			ErrorCode: "terminal_disabled",
			Error:     "remote terminal is not enabled on this host",
		})
		return
	}
	switch strings.ToLower(strings.TrimSpace(msg.Type)) {
	case protocol.TerminalMsgShells:
		if !s.enqueueTerminalOp(termOp{kind: termOpShells, msg: msg}) {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: strings.TrimSpace(msg.RequestID),
				ErrorCode: "too_many_requests",
				Error:     "too many pending terminal operations",
			})
		}
	case protocol.TerminalMsgSetDefault:
		if !s.enqueueTerminalOp(termOp{kind: termOpSetDefault, msg: msg}) {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: strings.TrimSpace(msg.RequestID),
				ErrorCode: "too_many_requests",
				Error:     "too many pending terminal operations",
			})
		}
	case protocol.TerminalMsgOpen:
		if !s.enqueueTerminalOp(termOp{kind: termOpOpen, msg: msg}) {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: strings.TrimSpace(msg.RequestID),
				ErrorCode: "too_many_requests",
				Error:     "too many pending terminal operations",
			})
		}
	case protocol.TerminalMsgInput:
		data, err := protocol.DecodeTerminalData(msg.Data)
		if err != nil || len(data) == 0 {
			return
		}
		reqID := strings.TrimSpace(msg.RequestID)
		s.terminalMu.Lock()
		if s.termClosed {
			s.terminalMu.Unlock()
			return
		}
		if reqID != "" && s.termReqID != "" && reqID != s.termReqID {
			s.terminalMu.Unlock()
			return
		}
		writer := s.termWriter
		opRunning := s.termOpRunning
		lifecycleStarted := s.termLifecycleStarted
		s.terminalMu.Unlock()
		if writer != nil {
			if err := writer.enqueue(data); errors.Is(err, errAgentPTYBackpressure) {
				_ = s.sendTerminalMsg(protocol.TerminalMessage{
					Type:      protocol.TerminalMsgError,
					RequestID: reqID,
					ErrorCode: "pty_input_backpressure",
					Error:     err.Error(),
				})
			}
			return
		}
		if opRunning {
			_ = s.enqueueTerminalOp(termOp{kind: termOpInput, msg: msg, pendingInput: data})
			return
		}
		if reqID != "" || lifecycleStarted {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: reqID,
				ErrorCode: "terminal_not_active",
				Error:     "remote terminal is not active",
			})
			return
		}
		_ = s.enqueueTerminalOp(termOp{kind: termOpOpen, msg: msg, pendingInput: data})
	case protocol.TerminalMsgResize:
		if !s.enqueueTerminalOp(termOp{kind: termOpResize, msg: msg}) {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: strings.TrimSpace(msg.RequestID),
				ErrorCode: "too_many_requests",
				Error:     "too many pending terminal operations",
			})
		}
	case protocol.TerminalMsgClose:
		if !s.enqueueTerminalOp(termOp{kind: termOpClose, msg: msg}) {
			_ = s.sendTerminalMsg(protocol.TerminalMessage{
				Type:      protocol.TerminalMsgError,
				RequestID: strings.TrimSpace(msg.RequestID),
				ErrorCode: "too_many_requests",
				Error:     "too many pending terminal operations",
			})
		}
	}
}

// cancelActiveTerminal terminates any running shell PTY when Terminal
// permission is revoked mid-session without permanently closing the channel.
func (s *liveSession) cancelActiveTerminal() {
	if s == nil {
		return
	}
	s.terminalMu.Lock()
	s.termOps = nil
	s.termGen++
	s.termOpSeq++
	s.termOpenCutoffSeq = s.termOpSeq
	sess := s.termSess
	writer := s.termWriter
	s.termSess = nil
	s.termWriter = nil
	s.termReqID = ""
	s.termShellID = ""
	s.terminalMu.Unlock()
	if writer != nil {
		writer.close()
	}
	if sess != nil {
		_ = sess.Close()
	}
}

func (s *liveSession) stopTerminal() {
	if s == nil {
		return
	}
	s.terminalMu.Lock()
	s.termClosed = true
	s.termOps = nil
	s.termGen++
	s.termOpSeq++
	s.termOpenCutoffSeq = s.termOpSeq
	sess := s.termSess
	writer := s.termWriter
	s.termSess = nil
	s.termWriter = nil
	s.termReqID = ""
	s.termShellID = ""
	s.terminalMu.Unlock()
	if writer != nil {
		writer.close()
	}
	if sess != nil {
		_ = sess.Close()
	}
}

func terminalErrorCode(err error) string {
	switch {
	case errors.Is(err, terminal.ErrShellNotFound):
		return "shell_not_found"
	case errors.Is(err, agentcli.ErrNoActiveConsoleUser),
		errors.Is(err, winlock.ErrConsoleUserMismatch),
		errors.Is(err, terminal.ErrSystemTerminalDenied):
		return "no_active_console_user"
	case errors.Is(err, terminal.ErrUnsupported):
		return "terminal_unsupported"
	case errors.Is(err, winlock.ErrReparsePointPath):
		return "policy_error"
	default:
		return "terminal_error"
	}
}
