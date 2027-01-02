package agentapp

import (
	"context"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

const (
	// agentPtyParkedRingBytes bounds detached stdout buffered per parked PTY.
	agentPtyParkedRingBytes = 64 * 1024
	// maxParkedAgentPtys caps simultaneously parked owner PTYs per host agent.
	maxParkedAgentPtys = 4
)

var (
	// agentPtyDisconnectGrace keeps a trusted owner's active raw CLI PTY alive
	// across transient WebRTC disconnects so reconnects resume seamlessly.
	agentPtyDisconnectGrace = 90 * time.Second

	// agentPtyAfterFunc wraps time.AfterFunc so unit tests can inject a
	// deterministic virtual clock without time.Sleep flakiness (L-108).
	agentPtyAfterFunc = func(d time.Duration, fn func()) agentPtyTimerHandle {
		return time.AfterFunc(d, fn)
	}
)

type agentPtyTimerHandle interface {
	Stop() bool
}

type parkedAgentPtyKey struct {
	agentID string
	cwdKey  string
	convID  string
}

func makeParkedAgentPtyKey(agentID, realCwd, convID string) parkedAgentPtyKey {
	cleanCwd := filepath.Clean(strings.TrimSpace(realCwd))
	if runtime.GOOS == "windows" {
		cleanCwd = strings.ToLower(cleanCwd)
	}
	return parkedAgentPtyKey{
		agentID: strings.ToLower(strings.TrimSpace(agentID)),
		cwdKey:  cleanCwd,
		convID:  strings.TrimSpace(convID),
	}
}

type agentPtyRingBuffer struct {
	buf   []byte
	start int
	size  int
	cap   int
}

func newAgentPtyRingBuffer(capacity int) agentPtyRingBuffer {
	if capacity <= 0 {
		capacity = agentPtyParkedRingBytes
	}
	return agentPtyRingBuffer{cap: capacity}
}

func (r *agentPtyRingBuffer) Write(p []byte) {
	if len(p) == 0 || r.cap <= 0 {
		return
	}
	if r.buf == nil {
		r.buf = make([]byte, r.cap)
	}
	if len(p) >= r.cap {
		copy(r.buf, p[len(p)-r.cap:])
		r.start = 0
		r.size = r.cap
		return
	}
	if r.size+len(p) > r.cap {
		drop := r.size + len(p) - r.cap
		r.start = (r.start + drop) % r.cap
		r.size -= drop
	}
	writePos := (r.start + r.size) % r.cap
	first := min(len(p), r.cap-writePos)
	copy(r.buf[writePos:], p[:first])
	if first < len(p) {
		copy(r.buf[0:], p[first:])
	}
	r.size += len(p)
}

func (r *agentPtyRingBuffer) Drain() []byte {
	if r.size == 0 || len(r.buf) == 0 {
		r.start = 0
		r.size = 0
		return nil
	}
	out := make([]byte, r.size)
	first := min(r.size, r.cap-r.start)
	copy(out[:first], r.buf[r.start:r.start+first])
	if first < r.size {
		copy(out[first:], r.buf[:r.size-first])
	}
	r.start = 0
	r.size = 0
	return out
}

type attachedAgentPtySink struct {
	sess      *liveSession
	requestID string
	epoch     uint64
	ctx       context.Context
	cancel    context.CancelFunc
}

type agentManagedPTY struct {
	agent    *agent
	agentID  string
	cwd      string
	convID   string
	runner   *agentcli.Runner
	sess     *terminal.Session
	writer   *agentPtyWriter
	parkedAt time.Time

	deliverMu sync.Mutex
	mu        sync.Mutex
	attached  *attachedAgentPtySink
	parked    bool
	parkGen   uint64
	ring      agentPtyRingBuffer
	exited    bool
	exitCode  int

	timerMu    sync.Mutex
	graceTimer agentPtyTimerHandle

	closeOnce sync.Once
	done      chan struct{}
}

func newAgentManagedPTY(
	ag *agent,
	agentID, realCwd, convID string,
	runner *agentcli.Runner,
	sess *terminal.Session,
	writer *agentPtyWriter,
) *agentManagedPTY {
	mp := &agentManagedPTY{
		agent:   ag,
		agentID: strings.TrimSpace(agentID),
		cwd:     strings.TrimSpace(realCwd),
		convID:  strings.TrimSpace(convID),
		runner:  runner,
		sess:    sess,
		writer:  writer,
		ring:    newAgentPtyRingBuffer(agentPtyParkedRingBytes),
		done:    make(chan struct{}),
	}
	go mp.readLoop()
	return mp
}

func (mp *agentManagedPTY) isAlive() bool {
	if mp == nil || mp.runner == nil || mp.sess == nil {
		return false
	}
	mp.mu.Lock()
	exited := mp.exited
	mp.mu.Unlock()
	return !exited && mp.runner.IsActivePTY(mp.sess)
}

func (mp *agentManagedPTY) swapGraceTimer(t agentPtyTimerHandle) agentPtyTimerHandle {
	if mp == nil {
		return nil
	}
	mp.timerMu.Lock()
	old := mp.graceTimer
	mp.graceTimer = t
	mp.timerMu.Unlock()
	return old
}

func (mp *agentManagedPTY) takeGraceTimer() agentPtyTimerHandle {
	return mp.swapGraceTimer(nil)
}

func (mp *agentManagedPTY) setGraceTimer(t agentPtyTimerHandle) {
	if old := mp.swapGraceTimer(t); old != nil {
		old.Stop()
	}
}

func (mp *agentManagedPTY) stopGraceTimer() {
	if old := mp.takeGraceTimer(); old != nil {
		old.Stop()
	}
}

// attachToSession flushes any buffered detached stdout bytes in chronological
// order as AgentMsgPtyOutput frames (strictly after AgentMsgPtyReady) and binds
// live stdout delivery + policy watching to s. It never mutates mp.attached or
// mp.parked if s is already closed or no longer owns mp.
func (mp *agentManagedPTY) attachToSession(s *liveSession, requestID string, epoch uint64) bool {
	if mp == nil || s == nil || s.isAgentClosed() {
		return false
	}

	sinkCtx, sinkCancel := context.WithCancel(s.sessionContext())
	sink := &attachedAgentPtySink{
		sess:      s,
		requestID: requestID,
		epoch:     epoch,
		ctx:       sinkCtx,
		cancel:    sinkCancel,
	}

	mp.deliverMu.Lock()

	// Verify session ownership and reserve agentWG atomically before mutating
	// mp.attached / mp.parked so a concurrent stopAgentCLI parking mp can never
	// be clobbered. Lock order: mp.deliverMu -> s.agentMu -> mp.mu / mp.timerMu.
	s.agentMu.Lock()
	if s.agentClosed || s.sessionContext().Err() != nil || s.agentPtyManaged != mp {
		s.agentMu.Unlock()
		mp.deliverMu.Unlock()
		sinkCancel()
		return false
	}
	mp.mu.Lock()
	alreadyExited := mp.exited
	exitCode := mp.exitCode
	var prev *attachedAgentPtySink
	buffered := mp.ring.Drain()
	reservedWG := false
	if !alreadyExited {
		prev = mp.attached
		mp.attached = sink
		mp.parked = false
		s.agentWG.Add(1)
		reservedWG = true
	}
	mp.mu.Unlock()
	oldTimer := mp.takeGraceTimer()
	s.agentMu.Unlock()

	if oldTimer != nil {
		oldTimer.Stop()
	}
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}

	flushFailed := false
	for len(buffered) > 0 {
		n := min(len(buffered), agentPTYReadChunk)
		chunk := buffered[:n]
		buffered = buffered[n:]
		if !s.sendAgentMsgCtx(sinkCtx, protocol.AgentMessage{
			Type:      protocol.AgentMsgPtyOutput,
			RequestID: requestID,
			AgentID:   mp.agentID,
			Data:      protocol.EncodeAgentPtyData(chunk),
		}) {
			// Put unsent remainder back in exact chronological order and detach
			// cleanly so newer live chunks can never overtake stranded bytes.
			mp.mu.Lock()
			mp.ring.Write(chunk)
			mp.ring.Write(buffered)
			if mp.attached == sink {
				mp.attached = nil
			}
			mp.mu.Unlock()
			flushFailed = true
			break
		}
	}
	mp.deliverMu.Unlock()

	if flushFailed {
		sinkCancel()
		if reservedWG {
			s.agentWG.Done()
		}
		return false
	}

	if alreadyExited {
		sinkCancel()
		s.clearAttachedPTYState(mp, mp.writer, epoch)
		if !s.isAgentClosed() {
			s.sendAgentMsg(protocol.AgentMessage{
				Type:      protocol.AgentMsgPtyExit,
				RequestID: requestID,
				AgentID:   mp.agentID,
				ExitCode:  exitCode,
			})
		}
		return true
	}

	go func() {
		defer s.agentWG.Done()
		s.watchAttachedAgentPTY(mp, sink)
	}()
	return true
}

func (s *liveSession) watchAttachedAgentPTY(mp *agentManagedPTY, sink *attachedAgentPtySink) {
	interval := agentPolicyWatchInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-sink.ctx.Done():
			return
		case <-s.done:
			return
		case <-mp.done:
			return
		case <-ticker.C:
			if !mp.isAlive() {
				return
			}
			if !s.checkAgentPtyPolicy(sink.requestID, mp.agentID, mp.cwd, sink.epoch, false) {
				sink.cancel()
				return
			}
		}
	}
}

func (mp *agentManagedPTY) detachToParked() {
	if mp == nil {
		return
	}
	mp.mu.Lock()
	prev := mp.attached
	mp.attached = nil
	if !mp.exited {
		mp.parked = true
	}
	mp.mu.Unlock()
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}
}

func (mp *agentManagedPTY) detachAndClose() {
	if mp == nil {
		return
	}
	mp.stopGraceTimer()
	mp.mu.Lock()
	prev := mp.attached
	mp.attached = nil
	mp.parked = false
	mp.mu.Unlock()
	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	mp.close()
}

func (mp *agentManagedPTY) close() {
	if mp == nil {
		return
	}
	mp.closeOnce.Do(func() {
		mp.stopGraceTimer()
		mp.mu.Lock()
		prev := mp.attached
		mp.attached = nil
		mp.parked = false
		mp.mu.Unlock()
		if prev != nil && prev.cancel != nil {
			prev.cancel()
		}
		if mp.writer != nil {
			mp.writer.close()
		}
		if mp.runner != nil {
			_ = mp.runner.Close()
		} else if mp.sess != nil {
			_ = mp.sess.Close()
		}
	})
}

func (mp *agentManagedPTY) readLoop() {
	defer close(mp.done)

	buf := make([]byte, agentPTYReadChunk)
	for {
		n, err := mp.sess.Read(buf)
		if n > 0 && mp.runner != nil && mp.runner.IsActivePTY(mp.sess) {
			chunk := buf[:n]
			mp.deliverMu.Lock()
			mp.mu.Lock()
			att := mp.attached
			if att == nil {
				mp.ring.Write(chunk)
				mp.mu.Unlock()
				mp.deliverMu.Unlock()
			} else {
				// Always drain any pending buffered bytes before sending live
				// output so SCTP backpressure timeouts can never invert order.
				pending := mp.ring.Drain()
				mp.mu.Unlock()
				if !att.sess.checkAgentPtyPolicy(att.requestID, mp.agentID, mp.cwd, att.epoch, true) {
					att.cancel()
					mp.deliverMu.Unlock()
					go mp.detachAndClose()
					break
				}
				sendFailed := false
				for len(pending) > 0 {
					m := min(len(pending), agentPTYReadChunk)
					pChunk := pending[:m]
					pending = pending[m:]
					if !att.sess.sendAgentMsgCtx(att.ctx, protocol.AgentMessage{
						Type:      protocol.AgentMsgPtyOutput,
						RequestID: att.requestID,
						AgentID:   mp.agentID,
						Data:      protocol.EncodeAgentPtyData(pChunk),
					}) {
						mp.mu.Lock()
						mp.ring.Write(pChunk)
						mp.ring.Write(pending)
						mp.ring.Write(chunk)
						if mp.attached == att {
							mp.attached = nil
						}
						mp.mu.Unlock()
						if att.cancel != nil {
							att.cancel()
						}
						sendFailed = true
						break
					}
				}
				if !sendFailed {
					sent := att.sess.sendAgentMsgCtx(att.ctx, protocol.AgentMessage{
						Type:      protocol.AgentMsgPtyOutput,
						RequestID: att.requestID,
						AgentID:   mp.agentID,
						Data:      protocol.EncodeAgentPtyData(chunk),
					})
					if !sent {
						mp.mu.Lock()
						mp.ring.Write(chunk)
						if mp.attached == att {
							mp.attached = nil
						}
						mp.mu.Unlock()
						if att.cancel != nil {
							att.cancel()
						}
					}
				}
				mp.deliverMu.Unlock()
			}
		}
		if err != nil {
			if err != io.EOF && mp.agent != nil && mp.agent.log != nil {
				mp.agent.log.Debug("agent PTY read stopped", "agent_id", mp.agentID, "err", err)
			}
			break
		}
	}

	code, _ := mp.sess.Wait()
	wasActive := false
	if mp.runner != nil {
		wasActive = mp.runner.ClearPTYIf(mp.sess)
	}
	if mp.writer != nil {
		mp.writer.close()
	}
	_ = mp.sess.Close()
	mp.stopGraceTimer()

	mp.deliverMu.Lock()
	mp.mu.Lock()
	mp.exited = true
	mp.exitCode = code
	att := mp.attached
	mp.attached = nil
	mp.parked = false
	mp.mu.Unlock()
	mp.deliverMu.Unlock()

	if mp.agent != nil {
		mp.agent.untrackExitedParkedPTY(mp)
	}
	if att != nil {
		if att.cancel != nil {
			att.cancel()
		}
		att.sess.clearAttachedPTYState(mp, mp.writer, att.epoch)
		if wasActive && !att.sess.isAgentClosed() {
			att.sess.sendAgentMsg(protocol.AgentMessage{
				Type:      protocol.AgentMsgPtyExit,
				RequestID: att.requestID,
				AgentID:   mp.agentID,
				ExitCode:  code,
			})
		}
	}
}

func (s *liveSession) clearAttachedPTYState(mp *agentManagedPTY, writer *agentPtyWriter, epoch uint64) {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	if s.agentPtyManaged == mp {
		s.agentPtyManaged = nil
	}
	if s.agentPtyWriter == writer {
		s.agentPtyWriter = nil
	}
	if s.agentPtyActiveEpoch == epoch {
		s.agentPtyActiveEpoch = 0
		s.agentPtyReqID = ""
		s.agentPtyAgentID = ""
		s.agentPtyCwd = ""
		s.agentPtyConvID = ""
	}
	s.agentMu.Unlock()
}

// releaseOwnedPTYIfStillCurrent atomically releases mp from s only if mp is
// still s's current agentPtyManaged (i.e., not taken over/parked by a
// concurrent stopAgentCLI or replaced by a newer op).
func (s *liveSession) releaseOwnedPTYIfStillCurrent(mp *agentManagedPTY, epoch uint64) bool {
	if s == nil || mp == nil {
		return false
	}
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentPtyManaged != mp {
		return false
	}
	s.agentPtyManaged = nil
	if s.agentPtyWriter == mp.writer {
		s.agentPtyWriter = nil
	}
	if epoch == 0 || s.agentPtyActiveEpoch == epoch {
		s.agentPtyActiveEpoch = 0
		s.agentPtyReqID = ""
		s.agentPtyAgentID = ""
		s.agentPtyCwd = ""
		s.agentPtyConvID = ""
	}
	return true
}

func (a *agent) parkDetachedOwnerPTY(mp *agentManagedPTY) {
	if a == nil || mp == nil {
		if mp != nil {
			mp.detachAndClose()
		}
		return
	}
	grace := agentPtyDisconnectGrace
	if grace <= 0 || !mp.isAlive() {
		mp.detachAndClose()
		return
	}
	mp.detachToParked()
	key := makeParkedAgentPtyKey(mp.agentID, mp.cwd, mp.convID)

	afterFn := agentPtyAfterFunc
	if afterFn == nil {
		afterFn = func(d time.Duration, fn func()) agentPtyTimerHandle {
			return time.AfterFunc(d, fn)
		}
	}

	var evicted []*agentManagedPTY
	var oldTimer agentPtyTimerHandle
	var gen uint64

	a.parkedPtyMu.Lock()
	mp.mu.Lock()
	if mp.exited {
		mp.mu.Unlock()
		a.parkedPtyMu.Unlock()
		mp.detachAndClose()
		return
	}
	mp.parkGen++
	gen = mp.parkGen
	mp.parkedAt = time.Now()
	mp.mu.Unlock()

	if a.parkedPtys == nil {
		a.parkedPtys = make(map[parkedAgentPtyKey]*agentManagedPTY)
	}
	if prev := a.parkedPtys[key]; prev != nil && prev != mp {
		evicted = append(evicted, prev)
		delete(a.parkedPtys, key)
	}
	for len(a.parkedPtys) >= maxParkedAgentPtys {
		var oldestKey parkedAgentPtyKey
		var oldest *agentManagedPTY
		for k, cand := range a.parkedPtys {
			if oldest == nil || cand.parkedAt.Before(oldest.parkedAt) {
				oldestKey = k
				oldest = cand
			}
		}
		if oldest == nil {
			break
		}
		evicted = append(evicted, oldest)
		delete(a.parkedPtys, oldestKey)
	}
	a.parkedPtys[key] = mp
	// Arm graceTimer BEFORE releasing a.parkedPtyMu so a fast reclaimParkedPTY
	// always cancels or invalidates it cleanly via parkGen.
	oldTimer = mp.swapGraceTimer(afterFn(grace, func() {
		a.expireParkedPTY(key, mp, gen)
	}))
	a.parkedPtyMu.Unlock()

	if oldTimer != nil {
		oldTimer.Stop()
	}
	for _, old := range evicted {
		old.detachAndClose()
	}

	if !mp.isAlive() {
		a.expireParkedPTY(key, mp, gen)
		return
	}
	go a.watchParkedPTYPolicy(key, mp, gen)
}

func (a *agent) watchParkedPTYPolicy(key parkedAgentPtyKey, mp *agentManagedPTY, expectedGen uint64) {
	if a == nil || mp == nil {
		return
	}
	interval := agentPolicyWatchInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	bgDone := a.backgroundContext().Done()
	for {
		select {
		case <-bgDone:
			a.expireParkedPTY(key, mp, expectedGen)
			return
		case <-mp.done:
			return
		case <-ticker.C:
			mp.mu.Lock()
			stillParked := mp.parked && !mp.exited && mp.parkGen == expectedGen
			mp.mu.Unlock()
			if !stillParked {
				return
			}
			if !a.isParkedPTYAllowedByDiskPolicy(mp.agentID, mp.cwd) {
				a.expireParkedPTY(key, mp, expectedGen)
				return
			}
		}
	}
}

func (a *agent) isParkedPTYAllowedByDiskPolicy(agentID, cwd string) bool {
	if a == nil {
		return false
	}
	rawPolicy, err := a.loadAgentCLIPolicy()
	if err != nil || !rawPolicy.Enabled {
		return false
	}
	trimmedAgent := strings.ToLower(strings.TrimSpace(agentID))
	if trimmedAgent != "" {
		if cfg, exists := rawPolicy.FindAgentConfig(trimmedAgent); exists {
			if !cfg.Enabled {
				return false
			}
		} else if !isBuiltInAgentID(trimmedAgent) {
			return false
		}
	}
	if strings.TrimSpace(cwd) != "" {
		expanded := agentcli.ExpandOwnerPolicyForHostDrives(rawPolicy, a.effectiveAgentNativeHome(), filetransfer.ListLocalDriveRoots())
		if _, err := agentcli.ValidateWorkspaceDir(cwd, expanded.AllowedRoots); err != nil {
			return false
		}
	}
	return true
}

func (a *agent) expireParkedPTY(key parkedAgentPtyKey, mp *agentManagedPTY, expectedGen uint64) {
	if a == nil || mp == nil {
		return
	}
	removed := false
	a.parkedPtyMu.Lock()
	if cur := a.parkedPtys[key]; cur == mp {
		mp.mu.Lock()
		genMatch := expectedGen == 0 || mp.parkGen == expectedGen
		mp.mu.Unlock()
		if genMatch {
			delete(a.parkedPtys, key)
			removed = true
		}
	}
	a.parkedPtyMu.Unlock()
	if removed {
		mp.detachAndClose()
	}
}

func (a *agent) untrackExitedParkedPTY(mp *agentManagedPTY) {
	if a == nil || mp == nil {
		return
	}
	a.parkedPtyMu.Lock()
	for k, cur := range a.parkedPtys {
		if cur == mp {
			delete(a.parkedPtys, k)
		}
	}
	a.parkedPtyMu.Unlock()
}

func (a *agent) reclaimParkedPTY(agentID, realCwd, convID string) *agentManagedPTY {
	if a == nil {
		return nil
	}
	key := makeParkedAgentPtyKey(agentID, realCwd, convID)
	var oldTimer agentPtyTimerHandle
	a.parkedPtyMu.Lock()
	mp := a.parkedPtys[key]
	if mp != nil {
		delete(a.parkedPtys, key)
		mp.mu.Lock()
		mp.parkGen++
		mp.parked = false
		mp.mu.Unlock()
		oldTimer = mp.takeGraceTimer()
	}
	a.parkedPtyMu.Unlock()
	if oldTimer != nil {
		oldTimer.Stop()
	}
	if mp == nil {
		return nil
	}
	if !mp.isAlive() {
		mp.detachAndClose()
		return nil
	}
	return mp
}

func (a *agent) purgeAllParkedPTYs() {
	if a == nil {
		return
	}
	var toClose []*agentManagedPTY
	a.parkedPtyMu.Lock()
	for k, mp := range a.parkedPtys {
		if mp != nil {
			toClose = append(toClose, mp)
		}
		delete(a.parkedPtys, k)
	}
	a.parkedPtyMu.Unlock()
	for _, mp := range toClose {
		mp.detachAndClose()
	}
}

func (a *agent) purgeParkedPTYsForRun(agentID, realCwd, origCwd, convID string) {
	if a == nil {
		return
	}
	normAgent := strings.ToLower(strings.TrimSpace(agentID))
	normConv := strings.TrimSpace(convID)
	var toClose []*agentManagedPTY
	a.parkedPtyMu.Lock()
	for k, mp := range a.parkedPtys {
		if mp == nil {
			delete(a.parkedPtys, k)
			continue
		}
		sameConv := normConv != "" && mp.convID == normConv
		sameWorktree := (strings.TrimSpace(realCwd) != "" && agentWorkspacesOverlapInSameWorktree(mp.cwd, realCwd)) ||
			(strings.TrimSpace(origCwd) != "" && agentWorkspacesOverlapInSameWorktree(mp.cwd, origCwd))
		sameAgentInWorktree := normAgent != "" && strings.EqualFold(mp.agentID, normAgent) && (sameWorktree || (strings.TrimSpace(realCwd) == "" && strings.TrimSpace(origCwd) == ""))
		if sameConv || sameWorktree || sameAgentInWorktree {
			toClose = append(toClose, mp)
			delete(a.parkedPtys, k)
		}
	}
	a.parkedPtyMu.Unlock()
	for _, mp := range toClose {
		mp.detachAndClose()
	}
}

func (a *agent) purgeParkedPTYsForPolicyChange(policy agentcli.Policy, ownerAllowedRoots []string, disabledAgentID, removedRoot string) {
	if a == nil {
		return
	}
	if !policy.Enabled {
		a.purgeAllParkedPTYs()
		return
	}
	normDisabled := strings.ToLower(strings.TrimSpace(disabledAgentID))
	var toClose []*agentManagedPTY
	a.parkedPtyMu.Lock()
	for k, mp := range a.parkedPtys {
		if mp == nil {
			delete(a.parkedPtys, k)
			continue
		}
		mpAgent := strings.ToLower(strings.TrimSpace(mp.agentID))
		revoke := normDisabled != "" && mpAgent == normDisabled
		if !revoke && mpAgent != "" {
			if cfg, exists := policy.FindAgentConfig(mpAgent); exists {
				if !cfg.Enabled {
					revoke = true
				}
			} else if !isBuiltInAgentID(mpAgent) {
				revoke = true
			}
		}
		if !revoke && removedRoot != "" && strings.TrimSpace(mp.cwd) != "" {
			if _, vErr := agentcli.ValidateWorkspaceDir(mp.cwd, ownerAllowedRoots); vErr != nil {
				revoke = true
			}
		}
		if revoke {
			toClose = append(toClose, mp)
			delete(a.parkedPtys, k)
		}
	}
	a.parkedPtyMu.Unlock()
	for _, mp := range toClose {
		mp.detachAndClose()
	}
}
