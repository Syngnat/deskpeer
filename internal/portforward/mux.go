package portforward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

type Role uint8

const (
	RoleController Role = iota + 1
	RoleHost
)

// Transport abstracts the underlying ordered, reliable DataChannel.
type Transport interface {
	Send(data []byte) error
	BufferedAmount() uint64
	Ready() bool
}

// DataChannelTransport wraps a Pion WebRTC DataChannel.
type DataChannelTransport struct {
	DC *webrtc.DataChannel
}

func (t DataChannelTransport) Send(data []byte) error {
	if t.DC == nil {
		return errors.New("port-forward data channel is nil")
	}
	return t.DC.Send(data)
}

func (t DataChannelTransport) BufferedAmount() uint64 {
	if t.DC == nil {
		return 0
	}
	return t.DC.BufferedAmount()
}

func (t DataChannelTransport) Ready() bool {
	return t.DC != nil && t.DC.ReadyState() == webrtc.DataChannelStateOpen
}

// MuxOptions configures a controller or host Mux instance.
type MuxOptions struct {
	Role           Role
	Transport      Transport
	PolicyProvider func() HostPolicy
	DialContext    func(ctx context.Context, network, addr string) (net.Conn, error)
	Listen         func(network, addr string) (net.Listener, error)
	Resolver       *net.Resolver
	OnCapsChanged  func(HostCapabilities)
	OnStateChanged func()
}

type ruleCounter struct {
	mu          sync.Mutex
	state       string
	boundAddr   string
	errorCode   string
	errText     string
	activeConns int
	totalConns  uint64
	bytesSent   uint64
	bytesRecv   uint64
}

func (rc *ruleCounter) snapshot(ruleID string) RuleRuntime {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return RuleRuntime{
		RuleID:      ruleID,
		State:       rc.state,
		BoundAddr:   rc.boundAddr,
		ErrorCode:   rc.errorCode,
		Error:       rc.errText,
		ActiveConns: rc.activeConns,
		TotalConns:  rc.totalConns,
		BytesSent:   rc.bytesSent,
		BytesRecv:   rc.bytesRecv,
	}
}

type activeForwardRule struct {
	rule     Rule
	listener net.Listener
	cancel   context.CancelFunc
}

type activeReverseControllerRule struct {
	rule      Rule
	requestID string
}

type activeHostListener struct {
	ruleID   string
	bindAddr string
	listener net.Listener
}

type pendingOpen struct {
	ch chan ControlMsg
}

type muxStream struct {
	id      uint32
	ruleID  string
	counter *ruleCounter
	conn    net.Conn
	mux     *Mux

	sendMu     sync.Mutex
	sendWindow int64
	sendWake   chan struct{}

	recvMu        sync.Mutex
	recvBuf       [][]byte
	recvQueued    int
	recvCreditRem int64
	recvEOF       bool
	recvWake      chan struct{}

	localEOF  atomic.Bool
	remoteEOF atomic.Bool
	closed    atomic.Bool
	closeOnce sync.Once
	closedCh  chan struct{}
}

// Mux multiplexes bidirectional TCP streams over a single ordered DataChannel.
type Mux struct {
	role           Role
	transport      Transport
	policyProvider func() HostPolicy
	dialContext    func(ctx context.Context, network, addr string) (net.Conn, error)
	listenFn       func(network, addr string) (net.Listener, error)
	resolver       *net.Resolver
	onCapsChanged  func(HostCapabilities)
	onStateChanged func()

	sendMu   sync.Mutex
	closed   atomic.Bool
	closedCh chan struct{}
	closeRun sync.Once
	syncMu   sync.Mutex
	syncReq  atomic.Uint64

	nextStreamID atomic.Uint32
	reqSeq       atomic.Uint64

	hostListenMu         sync.Mutex
	ctrlSem              chan struct{}
	pendingIncomingOpens int
	mu                   sync.Mutex
	streams              map[uint32]*muxStream
	pendingOpens         map[uint32]*pendingOpen
	forwardRules         map[string]*activeForwardRule
	reverseRules         map[string]*activeReverseControllerRule
	hostListeners        map[string]*activeHostListener
	counters             map[string]*ruleCounter
	hostCaps             HostCapabilities
	hostCapsLoaded       bool
}

func NewMux(opts MuxOptions) *Mux {
	dial := opts.DialContext
	if dial == nil {
		d := &net.Dialer{Timeout: DefaultDialTimeout, KeepAlive: 30 * time.Second}
		dial = d.DialContext
	}
	listenFn := opts.Listen
	if listenFn == nil {
		listenFn = net.Listen
	}
	policyFn := opts.PolicyProvider
	if policyFn == nil {
		policyFn = DefaultHostPolicy
	}
	m := &Mux{
		role:           opts.Role,
		transport:      opts.Transport,
		policyProvider: policyFn,
		dialContext:    dial,
		listenFn:       listenFn,
		resolver:       opts.Resolver,
		onCapsChanged:  opts.OnCapsChanged,
		onStateChanged: opts.OnStateChanged,
		closedCh:       make(chan struct{}),
		ctrlSem:        make(chan struct{}, DefaultMaxStreams+DefaultMaxListeners),
		streams:        make(map[uint32]*muxStream),
		pendingOpens:   make(map[uint32]*pendingOpen),
		forwardRules:   make(map[string]*activeForwardRule),
		reverseRules:   make(map[string]*activeReverseControllerRule),
		hostListeners:  make(map[string]*activeHostListener),
		counters:       make(map[string]*ruleCounter),
	}
	if opts.Role == RoleHost {
		// Host allocates even stream IDs: 2, 4, 6...
		m.nextStreamID.Store(0)
	} else {
		// Controller allocates odd stream IDs: 1, 3, 5...
		m.nextStreamID.Store(1)
	}
	return m
}

func (m *Mux) allocStreamID() uint32 {
	if m.role == RoleHost {
		return m.nextStreamID.Add(2)
	}
	// First call returns 1, then 3, 5...
	return m.nextStreamID.Add(2) - 2
}

func (m *Mux) nextRequestID() string {
	return strconv.FormatUint(m.reqSeq.Add(1), 10)
}

func (m *Mux) spawnControl(fn func()) {
	if m == nil || fn == nil {
		return
	}
	select {
	case m.ctrlSem <- struct{}{}:
		go func() {
			defer func() { <-m.ctrlSem }()
			fn()
		}()
	default:
	}
}

func (m *Mux) Closed() bool {
	return m == nil || m.closed.Load()
}

func (m *Mux) Close() {
	if m == nil {
		return
	}
	m.closeRun.Do(func() {
		m.closed.Store(true)
		close(m.closedCh)

		m.hostListenMu.Lock()
		hostLns := make([]*activeHostListener, 0, len(m.hostListeners))
		for _, hl := range m.hostListeners {
			hostLns = append(hostLns, hl)
		}
		clear(m.hostListeners)
		m.hostListenMu.Unlock()

		m.mu.Lock()
		fwds := make([]*activeForwardRule, 0, len(m.forwardRules))
		for _, r := range m.forwardRules {
			fwds = append(fwds, r)
		}
		clear(m.forwardRules)
		clear(m.reverseRules)

		streams := make([]*muxStream, 0, len(m.streams))
		for _, s := range m.streams {
			streams = append(streams, s)
		}
		clear(m.streams)

		for id, po := range m.pendingOpens {
			close(po.ch)
			delete(m.pendingOpens, id)
		}
		for _, rc := range m.counters {
			rc.mu.Lock()
			if rc.state == RuleStateListening || rc.state == RuleStatePending {
				rc.state = RuleStateStopped
			}
			rc.activeConns = 0
			rc.mu.Unlock()
		}
		m.mu.Unlock()

		for _, f := range fwds {
			if f.cancel != nil {
				f.cancel()
			}
			if f.listener != nil {
				_ = f.listener.Close()
			}
		}
		for _, hl := range hostLns {
			if hl.listener != nil {
				_ = hl.listener.Close()
			}
		}
		for _, s := range streams {
			s.closeLocal(false)
		}
		m.notifyStateChanged()
	})
}

func (m *Mux) notifyStateChanged() {
	if m != nil && m.onStateChanged != nil {
		m.onStateChanged()
	}
}

func (m *Mux) HostCapabilities() (HostCapabilities, bool) {
	if m == nil {
		return HostCapabilities{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hostCaps, m.hostCapsLoaded
}

func (m *Mux) SendHello() error {
	if m == nil || m.role != RoleHost {
		return nil
	}
	caps := m.policyProvider().Capabilities()
	return m.sendControl(ControlMsg{
		Type: CtrlHello,
		Caps: &caps,
	})
}

func (m *Mux) sendFrame(raw []byte, abortCh <-chan struct{}) error {
	if m == nil || m.closed.Load() || m.transport == nil {
		return net.ErrClosed
	}
	m.sendMu.Lock()
	defer m.sendMu.Unlock()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if m.closed.Load() || !m.transport.Ready() {
			return net.ErrClosed
		}
		if abortCh != nil {
			select {
			case <-abortCh:
				return net.ErrClosed
			default:
			}
		}
		if m.transport.BufferedAmount() <= MaxChannelBufferedAmount {
			return m.transport.Send(raw)
		}
		if time.Now().After(deadline) {
			return errors.New("port-forward channel backpressure timeout")
		}
		t := time.NewTimer(2 * time.Millisecond)
		select {
		case <-t.C:
		case <-m.closedCh:
			t.Stop()
			return net.ErrClosed
		case <-abortCh:
			t.Stop()
			return net.ErrClosed
		}
	}
}

func (m *Mux) sendControl(msg ControlMsg) error {
	raw, err := EncodeControlFrame(msg)
	if err != nil {
		return err
	}
	return m.sendFrame(raw, nil)
}

// HandleMessage processes one binary frame from the DataChannel without blocking.
func (m *Mux) HandleMessage(raw []byte) {
	if m == nil || m.closed.Load() {
		return
	}
	frameType, streamID, payload, err := DecodeFrame(raw)
	if err != nil {
		return
	}
	switch frameType {
	case FrameControl:
		msg, err := DecodeControlPayload(payload)
		if err != nil {
			return
		}
		m.handleControl(msg)
	case FrameData:
		m.handleData(streamID, payload)
	case FrameWindow:
		delta, err := DecodeWindowPayload(payload)
		if err != nil || delta == 0 {
			return
		}
		m.handleWindow(streamID, delta)
	case FrameEOF:
		m.handleEOF(streamID)
	case FrameReset:
		m.handleReset(streamID)
	}
}

func (m *Mux) handleControl(msg ControlMsg) {
	switch msg.Type {
	case CtrlHello:
		if msg.Caps != nil {
			m.mu.Lock()
			m.hostCaps = *msg.Caps
			m.hostCapsLoaded = true
			m.mu.Unlock()
			if m.onCapsChanged != nil {
				m.onCapsChanged(*msg.Caps)
			}
			m.notifyStateChanged()
		}
	case CtrlOpen:
		m.spawnControl(func() { m.handleIncomingOpen(msg) })
	case CtrlOpenAck:
		m.mu.Lock()
		po := m.pendingOpens[msg.StreamID]
		if po != nil {
			delete(m.pendingOpens, msg.StreamID)
		}
		m.mu.Unlock()
		if po != nil {
			select {
			case po.ch <- msg:
			default:
			}
		}
	case CtrlListenReq:
		if m.role == RoleHost {
			m.spawnControl(func() { m.handleHostListenReq(msg) })
		}
	case CtrlListenAck:
		if m.role == RoleController {
			m.handleControllerListenAck(msg)
		}
	case CtrlUnlisten:
		if m.role == RoleHost {
			m.spawnControl(func() { m.handleHostUnlisten(msg) })
		}
	case CtrlUnlistenAck:
		// Informational acknowledgement; local state already updated on unlisten.
	}
}

func (m *Mux) newStream(id uint32, ruleID string, conn net.Conn, initialSendWin uint32) *muxStream {
	if initialSendWin == 0 || initialSendWin > InitialStreamWindow {
		initialSendWin = InitialStreamWindow
	}
	rc := m.ensureCounter(ruleID)
	s := &muxStream{
		id:            id,
		ruleID:        ruleID,
		counter:       rc,
		conn:          conn,
		mux:           m,
		sendWindow:    int64(initialSendWin),
		sendWake:      make(chan struct{}, 1),
		recvCreditRem: InitialStreamWindow,
		recvWake:      make(chan struct{}, 1),
		closedCh:      make(chan struct{}),
	}
	if rc != nil {
		rc.mu.Lock()
		rc.activeConns++
		rc.totalConns++
		rc.mu.Unlock()
	}
	return s
}

func (m *Mux) startStreamPumps(s *muxStream) {
	go s.tcpToMuxLoop()
	go s.muxToTCPLoop()
}

func (m *Mux) handleData(streamID uint32, payload []byte) {
	if len(payload) == 0 {
		return
	}
	m.mu.Lock()
	s := m.streams[streamID]
	m.mu.Unlock()
	if s == nil || s.closed.Load() {
		return
	}
	copied := make([]byte, len(payload))
	copy(copied, payload)

	s.recvMu.Lock()
	if s.recvEOF || s.recvCreditRem < int64(len(copied)) || s.recvQueued >= 4096 {
		s.recvMu.Unlock()
		go s.resetAndClose("flow control window exceeded")
		return
	}
	s.recvCreditRem -= int64(len(copied))
	s.recvBuf = append(s.recvBuf, copied)
	s.recvQueued++
	s.recvMu.Unlock()

	select {
	case s.recvWake <- struct{}{}:
	default:
	}
}

func (m *Mux) handleWindow(streamID, delta uint32) {
	m.mu.Lock()
	s := m.streams[streamID]
	m.mu.Unlock()
	if s == nil || s.closed.Load() {
		return
	}
	s.sendMu.Lock()
	s.sendWindow += int64(delta)
	if s.sendWindow > InitialStreamWindow*2 {
		s.sendWindow = InitialStreamWindow * 2
	}
	s.sendMu.Unlock()
	select {
	case s.sendWake <- struct{}{}:
	default:
	}
}

func (m *Mux) handleEOF(streamID uint32) {
	m.mu.Lock()
	s := m.streams[streamID]
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.recvMu.Lock()
	s.recvEOF = true
	s.recvMu.Unlock()
	select {
	case s.recvWake <- struct{}{}:
	default:
	}
}

func (m *Mux) handleReset(streamID uint32) {
	m.mu.Lock()
	s := m.streams[streamID]
	m.mu.Unlock()
	if s != nil {
		s.closeLocal(true)
	}
}

func (s *muxStream) tcpToMuxLoop() {
	buf := make([]byte, MaxDataPayload)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			off := 0
			for off < n {
				chunkSize := s.takeSendCredit(n - off)
				if chunkSize <= 0 {
					return
				}
				frame, encErr := EncodeFrame(FrameData, s.id, buf[off:off+chunkSize])
				if encErr != nil {
					s.resetAndClose(encErr.Error())
					return
				}
				if sendErr := s.mux.sendFrame(frame, s.closedCh); sendErr != nil {
					s.closeLocal(true)
					return
				}
				if s.counter != nil {
					s.counter.mu.Lock()
					s.counter.bytesSent += uint64(chunkSize)
					s.counter.mu.Unlock()
				}
				off += chunkSize
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				s.localEOF.Store(true)
				if eofFrame, encErr := EncodeFrame(FrameEOF, s.id, nil); encErr == nil {
					_ = s.mux.sendFrame(eofFrame, s.closedCh)
				}
				if s.remoteEOF.Load() {
					s.closeLocal(true)
				}
				return
			}
			if !s.closed.Load() {
				s.resetAndClose(err.Error())
			}
			return
		}
	}
}

func (s *muxStream) takeSendCredit(want int) int {
	if want > MaxDataPayload {
		want = MaxDataPayload
	}
	for {
		if s.closed.Load() || s.mux.closed.Load() {
			return 0
		}
		s.sendMu.Lock()
		if s.sendWindow > 0 {
			take := want
			if int64(take) > s.sendWindow {
				take = int(s.sendWindow)
			}
			s.sendWindow -= int64(take)
			s.sendMu.Unlock()
			return take
		}
		s.sendMu.Unlock()
		select {
		case <-s.sendWake:
		case <-s.closedCh:
			return 0
		case <-s.mux.closedCh:
			return 0
		}
	}
}

func (s *muxStream) muxToTCPLoop() {
	var unacked uint32
	for {
		var batch [][]byte
		var eof bool
		s.recvMu.Lock()
		if len(s.recvBuf) > 0 {
			batch = s.recvBuf
			s.recvBuf = nil
			s.recvQueued = 0
		}
		eof = s.recvEOF
		s.recvMu.Unlock()

		for _, chunk := range batch {
			if err := writeAll(s.conn, chunk); err != nil {
				if !s.closed.Load() {
					s.resetAndClose(err.Error())
				}
				return
			}
			n := uint32(len(chunk))
			if s.counter != nil {
				s.counter.mu.Lock()
				s.counter.bytesRecv += uint64(n)
				s.counter.mu.Unlock()
			}
			s.recvMu.Lock()
			s.recvCreditRem += int64(n)
			s.recvMu.Unlock()
			unacked += n
			if unacked >= WindowUpdateThreshold {
				if winFrame, err := EncodeWindowFrame(s.id, unacked); err == nil {
					if sendErr := s.mux.sendFrame(winFrame, s.closedCh); sendErr != nil {
						s.closeLocal(true)
						return
					}
				}
				unacked = 0
			}
		}

		if unacked > 0 && len(batch) > 0 {
			// Return remaining window credit promptly once burst drains so small
			// request/response protocols never stall near the window boundary.
			s.recvMu.Lock()
			pending := len(s.recvBuf)
			s.recvMu.Unlock()
			if pending == 0 && unacked >= 8192 {
				if winFrame, err := EncodeWindowFrame(s.id, unacked); err == nil {
					_ = s.mux.sendFrame(winFrame, s.closedCh)
				}
				unacked = 0
			}
		}

		if eof {
			s.remoteEOF.Store(true)
			closeTCPWrite(s.conn)
			if s.localEOF.Load() {
				s.closeLocal(true)
			}
			return
		}

		select {
		case <-s.recvWake:
		case <-s.closedCh:
			return
		case <-s.mux.closedCh:
			return
		}
	}
}

func (s *muxStream) resetAndClose(reason string) {
	if s == nil {
		return
	}
	if !s.closed.Load() && !s.mux.closed.Load() {
		var payload []byte
		if reason != "" {
			if len(reason) > 256 {
				reason = reason[:256]
			}
			payload = []byte(reason)
		}
		if frame, err := EncodeFrame(FrameReset, s.id, payload); err == nil {
			_ = s.mux.sendFrame(frame, nil)
		}
	}
	s.closeLocal(true)
}

func (s *muxStream) closeLocal(removeFromMap bool) {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.closedCh)
		if s.conn != nil {
			_ = s.conn.Close()
		}
		if removeFromMap && s.mux != nil {
			s.mux.mu.Lock()
			if cur := s.mux.streams[s.id]; cur == s {
				delete(s.mux.streams, s.id)
			}
			s.mux.mu.Unlock()
		}
		if s.counter != nil {
			s.counter.mu.Lock()
			if s.counter.activeConns > 0 {
				s.counter.activeConns--
			}
			s.counter.mu.Unlock()
		}
	})
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

func closeTCPWrite(conn net.Conn) {
	if conn == nil {
		return
	}
	type closeWriter interface {
		CloseWrite() error
	}
	if cw, ok := conn.(closeWriter); ok {
		_ = cw.CloseWrite()
	}
}

func formatRuleEndpoint(host string, port int) string {
	return net.JoinHostPort(NormalizeHost(host, "127.0.0.1"), strconv.Itoa(port))
}

func (m *Mux) ensureCounter(ruleID string) *ruleCounter {
	if ruleID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureCounterLocked(ruleID)
}

func (m *Mux) ensureCounterLocked(ruleID string) *ruleCounter {
	if ruleID == "" {
		return nil
	}
	rc := m.counters[ruleID]
	if rc == nil {
		rc = &ruleCounter{state: RuleStateStopped}
		m.counters[ruleID] = rc
	}
	return rc
}

func (m *Mux) setRuleState(ruleID, state, boundAddr, errCode, errText string) {
	if ruleID == "" {
		return
	}
	rc := m.ensureCounter(ruleID)
	rc.mu.Lock()
	rc.state = state
	if boundAddr != "" || state != RuleStateListening {
		rc.boundAddr = boundAddr
	}
	rc.errorCode = errCode
	rc.errText = errText
	rc.mu.Unlock()
	m.notifyStateChanged()
}

// SnapshotStats returns a consistent point-in-time map of rule runtimes.
func (m *Mux) SnapshotStats() map[string]RuleRuntime {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	items := make(map[string]*ruleCounter, len(m.counters))
	for k, v := range m.counters {
		items[k] = v
	}
	m.mu.Unlock()
	out := make(map[string]RuleRuntime, len(items))
	for id, rc := range items {
		out[id] = rc.snapshot(id)
	}
	return out
}

func (m *Mux) ActiveCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, rc := range m.counters {
		rc.mu.Lock()
		if rc.state == RuleStateListening || rc.state == RuleStatePending {
			count++
		}
		rc.mu.Unlock()
	}
	return count
}

func policyErrCode(err error, fallback string) string {
	var pe *PolicyError
	if errors.As(err, &pe) && pe.Code != "" {
		return pe.Code
	}
	return fallback
}

func fmtBindError(addr string, err error) string {
	return fmt.Sprintf("Bind %s failed: %v", addr, err)
}
