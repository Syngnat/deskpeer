package agentapp

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

const agentMaxPtyOpQueue = 64

type agentPtyOpKind int

const (
	agentPtyOpOpen agentPtyOpKind = iota + 1
	agentPtyOpResize
	agentPtyOpClose
)

type agentPtyOp struct {
	kind  agentPtyOpKind
	epoch uint64
	msg   protocol.AgentMessage
}

type agentPtyWriter struct {
	sess      *terminal.Session
	ch        chan []byte
	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool
}

func newAgentPtyWriter(sess *terminal.Session) *agentPtyWriter {
	w := &agentPtyWriter{
		sess: sess,
		ch:   make(chan []byte, agentPtyInputQueueCap),
	}
	go func() {
		for chunk := range w.ch {
			if _, err := w.sess.Write(chunk); err != nil {
				w.close()
				return
			}
		}
	}()
	return w
}

func (w *agentPtyWriter) enqueue(data []byte) error {
	if w == nil || len(data) == 0 {
		return agentcli.ErrPTYNotActive
	}
	copied := append([]byte(nil), data...)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return agentcli.ErrPTYNotActive
	}
	select {
	case w.ch <- copied:
		return nil
	default:
		return errAgentPTYBackpressure
	}
}

func (w *agentPtyWriter) close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.closed = true
	w.closeOnce.Do(func() { close(w.ch) })
	w.mu.Unlock()
}

// enqueueAgentPtyOp assigns a monotonic epoch synchronously in wire arrival
// order and feeds a single per-session worker so pty_open, pty_resize, and
// pty_close never reorder or kill a newer PTY.
func (s *liveSession) enqueueAgentPtyOp(kind agentPtyOpKind, msg protocol.AgentMessage) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentClosed {
		return true
	}
	coalesceResize := kind == agentPtyOpResize && len(s.agentPtyOps) > 0 && s.agentPtyOps[len(s.agentPtyOps)-1].kind == agentPtyOpResize
	if !coalesceResize && len(s.agentPtyOps) >= agentMaxPtyOpQueue {
		return false
	}
	s.agentPtySeq++
	epoch := s.agentPtySeq
	if kind == agentPtyOpOpen || kind == agentPtyOpClose {
		s.agentPtyCutoffEpoch = epoch
	}
	op := agentPtyOp{kind: kind, epoch: epoch, msg: msg}
	if coalesceResize {
		s.agentPtyOps[len(s.agentPtyOps)-1] = op
	} else {
		s.agentPtyOps = append(s.agentPtyOps, op)
	}
	if !s.agentPtyRunning {
		s.agentPtyRunning = true
		s.agentWG.Add(1)
		go func() {
			defer s.agentWG.Done()
			s.runAgentPtyWorker()
		}()
	}
	return true
}

func (s *liveSession) runAgentPtyWorker() {
	for {
		s.agentMu.Lock()
		if s.agentClosed || len(s.agentPtyOps) == 0 {
			if s.agentClosed {
				s.agentPtyOps = nil
			}
			s.agentPtyRunning = false
			s.agentMu.Unlock()
			return
		}
		op := s.agentPtyOps[0]
		s.agentPtyOps = s.agentPtyOps[1:]
		s.agentMu.Unlock()

		switch op.kind {
		case agentPtyOpOpen:
			s.execAgentPtyOpen(op)
		case agentPtyOpResize:
			s.execAgentPtyResize(op)
		case agentPtyOpClose:
			s.execAgentPtyClose(op)
		}
	}
}

func (s *liveSession) isPtyOpSupersededLocked(epoch uint64) bool {
	return s.agentClosed || epoch < s.agentPtyCutoffEpoch
}

func (s *liveSession) isPtyOpSuperseded(epoch uint64) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	return s.isPtyOpSupersededLocked(epoch)
}

func (s *liveSession) execAgentPtyOpen(op agentPtyOp) {
	msg := op.msg
	if s.isPtyOpSuperseded(op.epoch) {
		return
	}
	if err := s.validateGuestConversationResume(msg.ConversationID); err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "conversation_not_allowed", err.Error())
		return
	}
	policy, resolvedAgent, realCwd, err := s.resolveAgentAndCwd(msg.AgentID, msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	mode, _, mErr := s.sanitizeAgentModeAndPolicy(msg.Mode, msg.ApprovalPolicy, &resolvedAgent)
	if mErr != nil {
		s.sendAgentError(msg.RequestID, "", resolvedAgent.ID, agentCLIErrorCode(mErr), mErr.Error())
		return
	}
	msg.Mode = mode
	if s.isPtyOpSuperseded(op.epoch) {
		return
	}
	s.stopAgentHistoryWatch()
	s.evictWarmStreamRunner()

	runner := s.ensureAgentRunner()
	if runner == nil || s.isAgentClosed() {
		return
	}
	cols, rows := protocol.ClampTerminalSize(msg.Cols, msg.Rows)
	ptySess, err := runner.OpenPTY(agentcli.PTYOpenRequest{
		Agent:           resolvedAgent,
		Cwd:             realCwd,
		AllowedRoots:    policy.AllowedRoots,
		HomeDir:         s.agent.agentNativeHome,
		ConversationID:  msg.ConversationID,
		Mode:            msg.Mode,
		Model:           msg.Model,
		ReasoningEffort: msg.ReasoningEffort,
		Cols:            cols,
		Rows:            rows,
	})
	if err != nil {
		s.sendAgentError(msg.RequestID, "", resolvedAgent.ID, agentCLIErrorCode(err), err.Error())
		return
	}

	s.agentMu.Lock()
	if s.isPtyOpSupersededLocked(op.epoch) || !runner.IsActivePTY(ptySess) {
		s.agentMu.Unlock()
		runner.ClearPTYIf(ptySess)
		_ = ptySess.Close()
		return
	}
	writer := newAgentPtyWriter(ptySess)
	oldWriter := s.agentPtyWriter
	s.agentPtyWriter = writer
	s.agentPtyActiveEpoch = op.epoch
	s.agentPtyReqID = msg.RequestID
	s.agentPtyAgentID = resolvedAgent.ID
	s.agentPtyCwd = realCwd
	s.agentPtyRevoked = false
	s.agentMu.Unlock()
	if oldWriter != nil {
		oldWriter.close()
	}

	if s.isPtyOpSuperseded(op.epoch) || !runner.IsActivePTY(ptySess) {
		writer.close()
		runner.ClearPTYIf(ptySess)
		_ = ptySess.Close()
		return
	}

	s.addHostAudit("agent", fmt.Sprintf("正在远程使用 AI Agent 终端（%s）", resolvedAgent.ID))
	s.publishHostPresence()

	s.sendAgentMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgPtyReady,
		RequestID:      msg.RequestID,
		AgentID:        resolvedAgent.ID,
		Cwd:            realCwd,
		ConversationID: msg.ConversationID,
		Cols:           cols,
		Rows:           rows,
	})
	if !s.spawnAgentWorker(func() {
		s.streamAgentPTYOutput(runner, ptySess, writer, resolvedAgent.ID, realCwd, msg.RequestID, op.epoch)
	}) {
		writer.close()
		runner.ClearPTYIf(ptySess)
		_ = ptySess.Close()
	}
}

func (s *liveSession) execAgentPtyResize(op agentPtyOp) {
	msg := op.msg
	s.agentMu.Lock()
	if s.isPtyOpSupersededLocked(op.epoch) {
		s.agentMu.Unlock()
		return
	}
	activeAgentID := s.agentPtyAgentID
	activeCwd := s.agentPtyCwd
	activeEpoch := s.agentPtyActiveEpoch
	revoked := s.agentPtyRevoked
	hasWriter := s.agentPtyWriter != nil
	s.agentMu.Unlock()
	if revoked && !hasWriter {
		return
	}

	if strings.TrimSpace(activeAgentID) == "" {
		activeAgentID = msg.AgentID
	}
	if !s.checkAgentPtyPolicy(msg.RequestID, activeAgentID, activeCwd, activeEpoch, true) {
		return
	}
	if runner := s.ensureAgentRunner(); runner != nil {
		if err := runner.ResizePTY(msg.Cols, msg.Rows); err != nil {
			s.sendAgentError(msg.RequestID, "", activeAgentID, "pty_resize_failed", err.Error())
		}
	}
}

func (s *liveSession) execAgentPtyClose(op agentPtyOp) {
	s.agentMu.Lock()
	if s.agentClosed {
		s.agentMu.Unlock()
		return
	}
	// Never close a PTY opened at a strictly newer epoch than this close op.
	// Allow closing even when agentPtyActiveEpoch == 0 as long as this close
	// op has not been superseded by a newer cutoff epoch.
	if s.agentPtyActiveEpoch > 0 {
		if s.agentPtyActiveEpoch > op.epoch {
			s.agentMu.Unlock()
			return
		}
	} else if op.epoch < s.agentPtyCutoffEpoch {
		s.agentMu.Unlock()
		return
	}
	runner := s.agentRunner
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentPtyActiveEpoch = 0
	s.agentPtyReqID = ""
	s.agentPtyAgentID = ""
	s.agentPtyCwd = ""
	s.agentMu.Unlock()
	if writer != nil {
		writer.close()
	}
	if runner != nil {
		_ = runner.ClosePTY()
	}
}

func (s *liveSession) streamAgentPTYOutput(runner *agentcli.Runner, sess *terminal.Session, writer *agentPtyWriter, agentID, cwd, requestID string, epoch uint64) {
	ptyCtx, ptyCancel := context.WithCancel(s.sessionContext())
	defer ptyCancel()

	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		interval := agentPolicyWatchInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopWatch:
				return
			case <-ptyCtx.Done():
				return
			case <-s.done:
				return
			case <-ticker.C:
				if !runner.IsActivePTY(sess) {
					return
				}
				if !s.checkAgentPtyPolicy(requestID, agentID, cwd, epoch, false) {
					ptyCancel()
					return
				}
			}
		}
	}()
	defer func() {
		close(stopWatch)
		<-watchDone
	}()

	buf := make([]byte, agentPTYReadChunk)
	for {
		n, err := sess.Read(buf)
		if n > 0 && runner.IsActivePTY(sess) {
			if !s.checkAgentPtyPolicy(requestID, agentID, cwd, epoch, true) {
				ptyCancel()
				break
			}
			s.sendAgentMsgCtx(ptyCtx, protocol.AgentMessage{
				Type:      protocol.AgentMsgPtyOutput,
				RequestID: requestID,
				AgentID:   agentID,
				Data:      protocol.EncodeAgentPtyData(buf[:n]),
			})
		}
		if err != nil {
			if err != io.EOF && s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("agent PTY read stopped", "agent_id", agentID, "err", err)
			}
			break
		}
	}
	code, _ := sess.Wait()
	wasActive := runner.ClearPTYIf(sess)
	if writer != nil {
		writer.close()
	}
	s.agentMu.Lock()
	if s.agentPtyWriter == writer {
		s.agentPtyWriter = nil
	}
	if s.agentPtyActiveEpoch == epoch {
		s.agentPtyActiveEpoch = 0
		s.agentPtyReqID = ""
		s.agentPtyAgentID = ""
		s.agentPtyCwd = ""
	}
	s.agentMu.Unlock()
	_ = sess.Close()
	if wasActive && !s.isAgentClosed() {
		s.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyExit,
			RequestID: requestID,
			AgentID:   agentID,
			ExitCode:  code,
		})
	}
}

func (s *liveSession) handleAgentPtyInput(msg protocol.AgentMessage) {
	s.agentMu.Lock()
	writer := s.agentPtyWriter
	activeAgentID := s.agentPtyAgentID
	activeCwd := s.agentPtyCwd
	activeEpoch := s.agentPtyActiveEpoch
	revoked := s.agentPtyRevoked
	s.agentMu.Unlock()
	if revoked && writer == nil {
		return
	}
	if strings.TrimSpace(activeAgentID) == "" {
		activeAgentID = msg.AgentID
	}
	if !s.checkAgentPtyPolicy(msg.RequestID, activeAgentID, activeCwd, activeEpoch, true) {
		return
	}
	raw, err := protocol.DecodeAgentPtyData(msg.Data)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", activeAgentID, "invalid_pty_input", err.Error())
		return
	}
	if len(raw) == 0 {
		return
	}
	if writer == nil {
		s.sendAgentError(msg.RequestID, "", activeAgentID, "pty_not_active", agentcli.ErrPTYNotActive.Error())
		return
	}
	if err := writer.enqueue(raw); err != nil {
		s.sendAgentError(msg.RequestID, "", activeAgentID, agentCLIErrorCode(err), err.Error())
	}
}
