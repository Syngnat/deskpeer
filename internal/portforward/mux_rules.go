package portforward

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// SyncRules reconciles the controller's desired rules against live local forward
// listeners and remote reverse listeners without flapping unchanged rules.
func (m *Mux) SyncRules(rules []Rule) {
	if m == nil || m.role != RoleController || m.closed.Load() {
		return
	}
	reqSeq := m.syncReq.Add(1)
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	if m.closed.Load() || m.syncReq.Load() != reqSeq {
		return
	}

	desiredFwd := make(map[string]Rule)
	desiredRev := make(map[string]Rule)
	allKnown := make(map[string]bool, len(rules))

	for _, raw := range rules {
		r := NormalizeRule(raw)
		if r.ID == "" {
			continue
		}
		allKnown[r.ID] = true
		if !r.Enabled {
			continue
		}
		if err := ValidateRule(r); err != nil {
			m.setRuleState(r.ID, RuleStateError, "", ErrCodeInvalidRule, err.Error())
			continue
		}
		if r.Direction == DirectionReverse {
			desiredRev[r.ID] = r
		} else {
			desiredFwd[r.ID] = r
		}
	}

	var stopFwds []*activeForwardRule
	var startFwds []Rule
	var sendUnlistens []string
	var sendListens []activeReverseControllerRule

	m.mu.Lock()
	if m.closed.Load() || m.syncReq.Load() != reqSeq {
		m.mu.Unlock()
		return
	}
	// 1. Reconcile forward listeners.
	for id, cur := range m.forwardRules {
		next, want := desiredFwd[id]
		if !want || !forwardRulesEqual(cur.rule, next) {
			stopFwds = append(stopFwds, cur)
			delete(m.forwardRules, id)
			if !want {
				rc := m.ensureCounterLocked(id)
				rc.mu.Lock()
				rc.state = RuleStateStopped
				rc.boundAddr = ""
				rc.errorCode = ""
				rc.errText = ""
				rc.mu.Unlock()
			}
		}
	}
	for id, r := range desiredFwd {
		if _, exists := m.forwardRules[id]; !exists {
			startFwds = append(startFwds, r)
		}
	}

	// 2. Reconcile reverse listeners.
	for id, cur := range m.reverseRules {
		next, want := desiredRev[id]
		if !want || !reverseRulesEqual(cur.rule, next) {
			delete(m.reverseRules, id)
			sendUnlistens = append(sendUnlistens, id)
			if !want {
				rc := m.ensureCounterLocked(id)
				rc.mu.Lock()
				rc.state = RuleStateStopped
				rc.boundAddr = ""
				rc.errorCode = ""
				rc.errText = ""
				rc.mu.Unlock()
			}
		}
	}
	for id, r := range desiredRev {
		if _, exists := m.reverseRules[id]; !exists {
			reqID := m.nextRequestID()
			entry := &activeReverseControllerRule{rule: r, requestID: reqID}
			m.reverseRules[id] = entry
			rc := m.ensureCounterLocked(id)
			rc.mu.Lock()
			rc.state = RuleStatePending
			rc.errorCode = ""
			rc.errText = ""
			rc.mu.Unlock()
			sendListens = append(sendListens, *entry)
		}
	}

	// Mark disabled known rules as stopped if they have no live listener.
	for id := range allKnown {
		if _, ok := desiredFwd[id]; ok {
			continue
		}
		if _, ok := desiredRev[id]; ok {
			continue
		}
		if rc := m.counters[id]; rc != nil {
			rc.mu.Lock()
			if rc.state != RuleStateStopped {
				rc.state = RuleStateStopped
				rc.boundAddr = ""
				rc.errorCode = ""
				rc.errText = ""
			}
			rc.mu.Unlock()
		}
	}
	m.mu.Unlock()

	for _, f := range stopFwds {
		if f.cancel != nil {
			f.cancel()
		}
		if f.listener != nil {
			_ = f.listener.Close()
		}
	}
	for _, r := range startFwds {
		if m.closed.Load() || m.syncReq.Load() != reqSeq {
			break
		}
		m.startForwardListener(r)
	}
	if m.syncReq.Load() != reqSeq {
		m.mu.Lock()
		for _, rev := range sendListens {
			if cur := m.reverseRules[rev.rule.ID]; cur != nil && cur.requestID == rev.requestID {
				delete(m.reverseRules, rev.rule.ID)
				if rc := m.counters[rev.rule.ID]; rc != nil {
					rc.mu.Lock()
					if rc.state == RuleStatePending {
						rc.state = RuleStateStopped
					}
					rc.mu.Unlock()
				}
			}
		}
		m.mu.Unlock()
		for _, id := range sendUnlistens {
			_ = m.sendControl(ControlMsg{
				Type:      CtrlUnlisten,
				RequestID: m.nextRequestID(),
				RuleID:    id,
			})
		}
		m.notifyStateChanged()
		return
	}
	for _, id := range sendUnlistens {
		_ = m.sendControl(ControlMsg{
			Type:      CtrlUnlisten,
			RequestID: m.nextRequestID(),
			RuleID:    id,
		})
	}
	for _, rev := range sendListens {
		if err := m.sendControl(ControlMsg{
			Type:       CtrlListenReq,
			RequestID:  rev.requestID,
			RuleID:     rev.rule.ID,
			BindHost:   rev.rule.RemoteHost,
			BindPort:   rev.rule.RemotePort,
			TargetHost: rev.rule.LocalHost,
			TargetPort: rev.rule.LocalPort,
		}); err != nil {
			m.mu.Lock()
			if cur := m.reverseRules[rev.rule.ID]; cur != nil && cur.requestID == rev.requestID {
				delete(m.reverseRules, rev.rule.ID)
			}
			m.mu.Unlock()
			m.setRuleState(rev.rule.ID, RuleStateError, "", ErrCodeBindFailed, err.Error())
		}
	}
	m.notifyStateChanged()
}

func forwardRulesEqual(a, b Rule) bool {
	return a.LocalHost == b.LocalHost &&
		a.LocalPort == b.LocalPort &&
		a.RemoteHost == b.RemoteHost &&
		a.RemotePort == b.RemotePort
}

func reverseRulesEqual(a, b Rule) bool {
	return a.RemoteHost == b.RemoteHost &&
		a.RemotePort == b.RemotePort &&
		a.LocalHost == b.LocalHost &&
		a.LocalPort == b.LocalPort
}

func (m *Mux) startForwardListener(r Rule) {
	bindAddr := formatRuleEndpoint(r.LocalHost, r.LocalPort)
	ln, err := m.listenFn("tcp", bindAddr)
	if err != nil {
		m.setRuleState(r.ID, RuleStateError, "", ErrCodeBindFailed, fmtBindError(bindAddr, err))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	entry := &activeForwardRule{
		rule:     r,
		listener: ln,
		cancel:   cancel,
	}
	m.mu.Lock()
	if m.closed.Load() {
		m.mu.Unlock()
		cancel()
		_ = ln.Close()
		return
	}
	if prev := m.forwardRules[r.ID]; prev != nil {
		if prev.cancel != nil {
			prev.cancel()
		}
		if prev.listener != nil {
			_ = prev.listener.Close()
		}
	}
	m.forwardRules[r.ID] = entry
	m.mu.Unlock()

	m.setRuleState(r.ID, RuleStateListening, ln.Addr().String(), "", "")
	go m.acceptForwardLoop(ctx, entry)
}

func (m *Mux) acceptForwardLoop(ctx context.Context, entry *activeForwardRule) {
	for {
		conn, err := entry.listener.Accept()
		if err != nil {
			if ctx.Err() != nil || m.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(25 * time.Millisecond)
			continue
		}
		go m.openOutboundStream(entry.rule, conn, DirectionForward, "")
	}
}

func (m *Mux) openOutboundStream(rule Rule, conn net.Conn, direction string, hostBindAddr string) {
	if m.closed.Load() {
		_ = conn.Close()
		return
	}
	if m.role == RoleHost && direction == DirectionReverse && hostBindAddr != "" &&
		!HostListenerAllowed(m.policyProvider().Normalized(), hostBindAddr) {
		_ = conn.Close()
		return
	}
	streamID := m.allocStreamID()
	po := &pendingOpen{ch: make(chan ControlMsg, 1)}
	// Pre-register the stream before sending CtrlOpen so server-speaks-first
	// protocols (SSH/MySQL/SMTP banners arriving immediately after CtrlOpenAck
	// on the ordered DataChannel) are buffered in recvBuf instead of dropped.
	s := m.newStream(streamID, rule.ID, conn, InitialStreamWindow)

	m.mu.Lock()
	if m.closed.Load() {
		m.mu.Unlock()
		s.closeLocal(false)
		return
	}
	maxStreams := DefaultMaxStreams
	if m.role == RoleHost {
		maxStreams = m.policyProvider().Normalized().MaxStreams
	} else if m.hostCapsLoaded && m.hostCaps.MaxStreams > 0 {
		maxStreams = m.hostCaps.MaxStreams
	}
	if len(m.streams)+m.pendingIncomingOpens >= maxStreams {
		m.mu.Unlock()
		s.closeLocal(false)
		return
	}
	m.streams[streamID] = s
	m.pendingOpens[streamID] = po
	m.mu.Unlock()

	openMsg := ControlMsg{
		Type:       CtrlOpen,
		StreamID:   streamID,
		RuleID:     rule.ID,
		Direction:  direction,
		InitWindow: InitialStreamWindow,
	}
	if direction == DirectionForward {
		openMsg.TargetHost = rule.RemoteHost
		openMsg.TargetPort = rule.RemotePort
	}
	if err := m.sendControl(openMsg); err != nil {
		m.mu.Lock()
		delete(m.pendingOpens, streamID)
		m.mu.Unlock()
		s.closeLocal(true)
		return
	}

	timeout := DefaultDialTimeout + 2*time.Second
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	var ack ControlMsg
	var ok bool
	select {
	case ack, ok = <-po.ch:
		if !ok {
			s.closeLocal(true)
			return
		}
	case <-s.closedCh:
		m.mu.Lock()
		delete(m.pendingOpens, streamID)
		m.mu.Unlock()
		return
	case <-m.closedCh:
		s.closeLocal(true)
		return
	case <-timer.C:
		m.mu.Lock()
		delete(m.pendingOpens, streamID)
		m.mu.Unlock()
		s.closeLocal(true)
		return
	}

	if !ack.OK {
		s.closeLocal(true)
		if m.role == RoleController && ack.Error != "" &&
			(ack.ErrorCode == ErrCodeDisabled || ack.ErrorCode == ErrCodeLoopbackOnly || ack.ErrorCode == ErrCodeForbidden) {
			m.setRuleState(rule.ID, RuleStateError, "", ack.ErrorCode, ack.Error)
		}
		return
	}

	if ack.InitWindow > 0 && ack.InitWindow < InitialStreamWindow {
		s.sendMu.Lock()
		s.sendWindow = int64(ack.InitWindow)
		s.sendMu.Unlock()
	}
	if m.role == RoleHost && direction == DirectionReverse && hostBindAddr != "" &&
		!HostListenerAllowed(m.policyProvider().Normalized(), hostBindAddr) {
		s.resetAndClose("host policy changed")
		return
	}
	if s.closed.Load() || m.closed.Load() {
		s.closeLocal(true)
		return
	}
	m.startStreamPumps(s)
}

func (m *Mux) handleIncomingOpen(msg ControlMsg) {
	if msg.StreamID == 0 {
		return
	}
	reject := func(code, errText string) {
		_ = m.sendControl(ControlMsg{
			Type:      CtrlOpenAck,
			StreamID:  msg.StreamID,
			OK:        false,
			ErrorCode: code,
			Error:     errText,
		})
	}

	var dialAddr string
	var dialTimeout time.Duration
	var ruleID string
	var maxStreams int
	reserved := false
	defer func() {
		if reserved {
			m.mu.Lock()
			m.pendingIncomingOpens--
			m.mu.Unlock()
		}
	}()

	if m.role == RoleHost {
		policy := m.policyProvider().Normalized()
		dialTimeout = policy.DialTimeout
		maxStreams = policy.MaxStreams
		if !policy.Enabled {
			reject(ErrCodeDisabled, "Port forwarding is disabled on the remote device.")
			return
		}
		m.mu.Lock()
		if m.closed.Load() {
			m.mu.Unlock()
			return
		}
		if len(m.streams)+m.pendingIncomingOpens >= maxStreams {
			m.mu.Unlock()
			reject(ErrCodeLimitReached, "Maximum concurrent port-forward connections reached.")
			return
		}
		m.pendingIncomingOpens++
		reserved = true
		m.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
		resolved, err := ResolveAndValidateDialTarget(ctx, m.resolver, policy, msg.TargetHost, msg.TargetPort)
		cancel()
		if err != nil {
			reject(policyErrCode(err, ErrCodeDialFailed), err.Error())
			return
		}
		fresh := m.policyProvider().Normalized()
		if !fresh.Enabled {
			reject(ErrCodeDisabled, "Port forwarding is disabled on the remote device.")
			return
		}
		if err := validatePolicyDialAddr(fresh, resolved); err != nil {
			reject(policyErrCode(err, ErrCodeDialFailed), err.Error())
			return
		}
		dialTimeout = fresh.DialTimeout
		maxStreams = fresh.MaxStreams
		dialAddr = resolved
		ruleID = msg.RuleID
	} else {
		// Security invariant: controller ONLY dials locally-configured enabled
		// reverse rules looked up by rule_id; never trust wire target host/port.
		if msg.Direction != DirectionReverse || strings.TrimSpace(msg.RuleID) == "" {
			reject(ErrCodeForbidden, "Unsolicited stream rejected by controller.")
			return
		}
		m.mu.Lock()
		rev := m.reverseRules[msg.RuleID]
		if m.closed.Load() {
			m.mu.Unlock()
			return
		}
		if rev == nil || !rev.rule.Enabled {
			m.mu.Unlock()
			reject(ErrCodeForbidden, "Reverse rule is not active on controller.")
			return
		}
		if len(m.streams)+m.pendingIncomingOpens >= DefaultMaxStreams {
			m.mu.Unlock()
			reject(ErrCodeLimitReached, "Maximum concurrent port-forward connections reached.")
			return
		}
		m.pendingIncomingOpens++
		reserved = true
		m.mu.Unlock()
		dialAddr = net.JoinHostPort(NormalizeHost(rev.rule.LocalHost, "127.0.0.1"), strconv.Itoa(rev.rule.LocalPort))
		dialTimeout = DefaultDialTimeout
		ruleID = rev.rule.ID
		maxStreams = DefaultMaxStreams
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	conn, err := m.dialContext(ctx, "tcp", dialAddr)
	cancel()
	if err != nil {
		reject(ErrCodeDialFailed, fmt.Sprintf("Connect %s failed: %v", dialAddr, err))
		return
	}
	if m.role == RoleHost {
		fresh := m.policyProvider().Normalized()
		if !fresh.Enabled {
			_ = conn.Close()
			reject(ErrCodeDisabled, "Port forwarding is disabled on the remote device.")
			return
		}
		if err := validatePolicyDialAddr(fresh, dialAddr); err != nil {
			_ = conn.Close()
			reject(policyErrCode(err, ErrCodeDialFailed), err.Error())
			return
		}
		maxStreams = fresh.MaxStreams
	}
	if m.closed.Load() {
		_ = conn.Close()
		return
	}

	s := m.newStream(msg.StreamID, ruleID, conn, msg.InitWindow)
	m.mu.Lock()
	if m.closed.Load() {
		m.mu.Unlock()
		s.closeLocal(false)
		return
	}
	if m.role != RoleHost {
		rev := m.reverseRules[msg.RuleID]
		if rev == nil || !rev.rule.Enabled {
			m.mu.Unlock()
			s.closeLocal(false)
			reject(ErrCodeForbidden, "Reverse rule is not active on controller.")
			return
		}
	}
	if maxStreams > 0 && len(m.streams) >= maxStreams {
		m.mu.Unlock()
		s.closeLocal(false)
		reject(ErrCodeLimitReached, "Maximum concurrent port-forward connections reached.")
		return
	}
	if _, dup := m.streams[msg.StreamID]; dup {
		m.mu.Unlock()
		s.closeLocal(false)
		reject(ErrCodeInvalidRule, "Duplicate stream ID.")
		return
	}
	m.streams[msg.StreamID] = s
	m.mu.Unlock()

	if err := m.sendControl(ControlMsg{
		Type:       CtrlOpenAck,
		StreamID:   msg.StreamID,
		OK:         true,
		InitWindow: InitialStreamWindow,
	}); err != nil {
		s.closeLocal(true)
		return
	}
	m.startStreamPumps(s)
}

func (m *Mux) handleHostListenReq(msg ControlMsg) {
	sendAck := func(ok bool, boundAddr, errCode, errText string) {
		_ = m.sendControl(ControlMsg{
			Type:      CtrlListenAck,
			RequestID: msg.RequestID,
			RuleID:    msg.RuleID,
			OK:        ok,
			BoundAddr: boundAddr,
			ErrorCode: errCode,
			Error:     errText,
		})
	}
	ruleID := strings.TrimSpace(msg.RuleID)
	if ruleID == "" {
		sendAck(false, "", ErrCodeInvalidRule, "Reverse rule ID is required.")
		return
	}

	m.hostListenMu.Lock()
	if m.closed.Load() {
		m.hostListenMu.Unlock()
		return
	}
	policy := m.policyProvider().Normalized()
	existing := m.hostListeners[ruleID]
	bindAddr, err := ValidateReverseBind(policy, msg.BindHost, msg.BindPort)
	if err != nil {
		var closeOld net.Listener
		if existing != nil && !HostListenerAllowed(policy, existing.bindAddr) {
			delete(m.hostListeners, ruleID)
			closeOld = existing.listener
		}
		m.hostListenMu.Unlock()
		if closeOld != nil {
			_ = closeOld.Close()
		}
		sendAck(false, "", policyErrCode(err, ErrCodeForbidden), err.Error())
		return
	}
	if existing != nil {
		delete(m.hostListeners, ruleID)
		if existing.listener != nil {
			_ = existing.listener.Close()
		}
	}
	if len(m.hostListeners) >= policy.MaxListeners {
		m.hostListenMu.Unlock()
		sendAck(false, "", ErrCodeLimitReached, "Maximum remote reverse listeners reached.")
		return
	}

	ln, err := m.listenFn("tcp", bindAddr)
	if err != nil {
		m.hostListenMu.Unlock()
		sendAck(false, "", ErrCodeBindFailed, fmtBindError(bindAddr, err))
		return
	}
	hl := &activeHostListener{
		ruleID:   ruleID,
		bindAddr: ln.Addr().String(),
		listener: ln,
	}
	m.hostListeners[ruleID] = hl
	m.hostListenMu.Unlock()

	if freshPolicy := m.policyProvider().Normalized(); !HostListenerAllowed(freshPolicy, hl.bindAddr) {
		m.hostListenMu.Lock()
		if cur := m.hostListeners[ruleID]; cur == hl {
			delete(m.hostListeners, ruleID)
		}
		m.hostListenMu.Unlock()
		_ = ln.Close()
		code := ErrCodeForbidden
		text := "Reverse listener no longer satisfies host policy."
		if _, policyErr := ValidateReverseBind(freshPolicy, msg.BindHost, msg.BindPort); policyErr != nil {
			code = policyErrCode(policyErr, ErrCodeForbidden)
			text = policyErr.Error()
		}
		sendAck(false, "", code, text)
		return
	}
	sendAck(true, hl.bindAddr, "", "")
	go m.acceptHostReverseLoop(hl)
}

func (m *Mux) acceptHostReverseLoop(hl *activeHostListener) {
	for {
		if hl == nil || hl.listener == nil {
			return
		}
		if !HostListenerAllowed(m.policyProvider().Normalized(), hl.bindAddr) {
			m.hostListenMu.Lock()
			if cur := m.hostListeners[hl.ruleID]; cur == hl {
				delete(m.hostListeners, hl.ruleID)
			}
			m.hostListenMu.Unlock()
			_ = hl.listener.Close()
			m.notifyStateChanged()
			return
		}
		conn, err := hl.listener.Accept()
		if err != nil {
			if m.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(25 * time.Millisecond)
			continue
		}
		policy := m.policyProvider().Normalized()
		if !HostListenerAllowed(policy, hl.bindAddr) {
			_ = conn.Close()
			m.hostListenMu.Lock()
			if cur := m.hostListeners[hl.ruleID]; cur == hl {
				delete(m.hostListeners, hl.ruleID)
			}
			m.hostListenMu.Unlock()
			_ = hl.listener.Close()
			m.notifyStateChanged()
			return
		}
		go m.openOutboundStream(Rule{ID: hl.ruleID, Direction: DirectionReverse}, conn, DirectionReverse, hl.bindAddr)
	}
}

func (m *Mux) handleHostUnlisten(msg ControlMsg) {
	ruleID := strings.TrimSpace(msg.RuleID)
	m.hostListenMu.Lock()
	hl := m.hostListeners[ruleID]
	if hl != nil {
		delete(m.hostListeners, ruleID)
	}
	m.hostListenMu.Unlock()
	if hl != nil && hl.listener != nil {
		_ = hl.listener.Close()
	}
	_ = m.sendControl(ControlMsg{
		Type:      CtrlUnlistenAck,
		RequestID: msg.RequestID,
		RuleID:    ruleID,
		OK:        true,
	})
}

// ApplyHostPolicy reconciles live reverse listeners against a host policy.
func (m *Mux) ApplyHostPolicy(policy HostPolicy) {
	if m == nil || m.role != RoleHost {
		return
	}
	policy = policy.Normalized()
	var closeLns []net.Listener
	m.hostListenMu.Lock()
	for ruleID, hl := range m.hostListeners {
		if hl == nil || hl.listener == nil || !HostListenerAllowed(policy, hl.bindAddr) {
			if hl != nil && hl.listener != nil {
				closeLns = append(closeLns, hl.listener)
			}
			delete(m.hostListeners, ruleID)
		}
	}
	m.hostListenMu.Unlock()
	for _, ln := range closeLns {
		_ = ln.Close()
	}
	m.notifyStateChanged()
}

func (m *Mux) handleControllerListenAck(msg ControlMsg) {
	ruleID := strings.TrimSpace(msg.RuleID)
	if ruleID == "" {
		return
	}
	m.mu.Lock()
	cur := m.reverseRules[ruleID]
	matches := cur != nil && (msg.RequestID == "" || cur.requestID == msg.RequestID)
	m.mu.Unlock()
	if !matches {
		return
	}
	if msg.OK {
		m.setRuleState(ruleID, RuleStateListening, msg.BoundAddr, "", "")
	} else {
		m.setRuleState(ruleID, RuleStateError, "", msg.ErrorCode, msg.Error)
	}
}

func validatePolicyDialAddr(policy HostPolicy, dialAddr string) error {
	host, portText, err := net.SplitHostPort(dialAddr)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return err
	}
	_, err = ResolveAndValidateDialTarget(context.Background(), nil, policy, host, port)
	return err
}
